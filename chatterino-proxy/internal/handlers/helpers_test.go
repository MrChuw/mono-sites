package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"proxy/internal/config"
)

func TestBuildTargetURL(t *testing.T) {
	cases := []struct{ base, suffix, want string }{
		{"https://x/r/%1", "/a/b", "https://x/r/a/b"},
		{"https://x/r/", "/foo?a=1", "https://x/r/foo?a=1"},
		{"https://x/r", "", "https://x/r"},
		{"https://x/%1", "a", "https://x/a"},
	}
	for _, tc := range cases {
		if got := buildTargetURL(tc.base, tc.suffix); got != tc.want {
			t.Errorf("buildTargetURL(%q, %q) = %q, want %q", tc.base, tc.suffix, got, tc.want)
		}
	}
}

func TestCopyHeaders(t *testing.T) {
	src := http.Header{}
	src.Set("Connection", "keep-alive")
	src.Set("Transfer-Encoding", "chunked")
	src.Set("User-Agent", "evil")
	src.Add("X-Custom", "a")
	src.Add("X-Custom", "b")

	dst := http.Header{}
	dst.Set("X-Existing", "keep")
	copyHeaders(src, dst, "proxy/1")

	if got := dst.Get("User-Agent"); got != "proxy/1" {
		t.Fatalf("user agent = %q, want proxy/1", got)
	}
	if got := dst.Values("X-Custom"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("custom header = %v", got)
	}
	if dst.Get("X-Existing") != "keep" || dst.Get("Connection") != "" || dst.Get("Transfer-Encoding") != "" {
		t.Fatalf("unexpected headers after copy: %v", dst)
	}
}

func TestCopyResponseHeaders(t *testing.T) {
	src := http.Header{}
	src.Set("Connection", "keep-alive")
	src.Set("Content-Length", "10")
	src.Set("Content-Encoding", "gzip")
	src.Set("X-Keep", "yes")

	rec := httptest.NewRecorder()
	copyResponseHeaders(rec, src, "content-encoding")
	if rec.Header().Get("X-Keep") != "yes" {
		t.Fatalf("X-Keep missing: %v", rec.Header())
	}
	for _, excluded := range []string{"Connection", "Content-Length", "Content-Encoding"} {
		if rec.Header().Get(excluded) != "" {
			t.Errorf("%s should have been excluded: %v", excluded, rec.Header())
		}
	}
}

func TestElapsedTiming(t *testing.T) {
	start := time.Now().Add(-5 * time.Millisecond)
	ms, sec := elapsedTiming(start)
	if ms < 4 || ms > 50 || sec < 0.004 || sec > 0.05 {
		t.Fatalf("elapsedTiming = %v ms / %v s, want ~5 ms", ms, sec)
	}
}

func TestCompressionRoundTrip(t *testing.T) {
	payload := []byte("hello compression")
	for _, encoding := range []string{"gzip", "zstd", "br", ""} {
		t.Run(encoding, func(t *testing.T) {
			compressed, ok := recompressBody(payload, encoding)
			if !ok {
				t.Fatal("recompressBody failed")
			}
			reader, closeReader := decompressBody(io.NopCloser(bytes.NewReader(compressed)), encoding)
			defer closeReader()
			got, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(payload) {
				t.Fatalf("round trip = %q, want %q", got, payload)
			}
		})
	}
}

func TestAugmentJSONBody(t *testing.T) {
	body := []byte(`{"a":1,"x":"<b>"}`)
	out, ok := augmentJSONBody(body, "https://up", 1.5, 0.0015, func(m map[string]any) { m["b"] = 2 })
	if !ok {
		t.Fatal("augmentJSONBody failed")
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["a"] != float64(1) || got["b"] != float64(2) || got["x"] != "<b>" || got["proxy_instance"] != "https://up" {
		t.Fatalf("augmented body = %v", got)
	}
	elapsed, ok := got["proxy_elapsed"].(map[string]any)
	if !ok || elapsed["ms"] != 1.5 || elapsed["s"] != 0.0015 {
		t.Fatalf("proxy_elapsed = %v", got["proxy_elapsed"])
	}
	if bytes.Contains(out, []byte(`\u003c`)) {
		t.Fatalf("HTML should not be escaped: %s", out)
	}
	if _, ok := augmentJSONBody([]byte("not json"), "u", 0, 0, nil); ok {
		t.Fatal("invalid JSON should fail")
	}
	if _, ok := augmentJSONBody([]byte(`[1,2]`), "u", 0, 0, nil); ok {
		t.Fatal("JSON arrays should fail")
	}
}

func TestBuildSuffixAndGetUpstream(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/rm/RyanPotat?chatterino-proxy-upstream=zonian&b=2&a=1", nil)
	suffix, upstream := buildSuffixAndGetUpstream(r, "/rm")
	if suffix != "/RyanPotat?a=1&b=2" || upstream != "zonian" {
		t.Fatalf("suffix/upstream = %q/%q", suffix, upstream)
	}
}

func TestSelectUpstreams(t *testing.T) {
	a := &config.Upstream{URL: "a", Path: "zonian"}
	b := &config.Upstream{URL: "b", Path: "rm"}
	cfg := &config.ServiceConfig{Upstreams: []*config.Upstream{a, b}}
	for _, tc := range []struct {
		param   string
		want    []*config.Upstream
		wantAll bool
	}{
		{"", []*config.Upstream{a, b}, true},
		{"all", []*config.Upstream{a, b}, true},
		{"zonian", []*config.Upstream{a}, false},
		{"rm,zonian", []*config.Upstream{b, a}, false},
		{"unknown", []*config.Upstream{a, b}, true},
	} {
		got, isAll := selectUpstreams(cfg, tc.param)
		if isAll != tc.wantAll || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("selectUpstreams(%q) = %v/%v, want %v/%v", tc.param, got, isAll, tc.want, tc.wantAll)
		}
	}
}

func TestBypassParamsAndFilter(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/rm/user?chatterino-proxy-bypass=RyanPotat,zonian,other,rm&chatterino-proxy-bypass2=Third,x", nil)
	got := parseBypassParams(r)
	if !reflect.DeepEqual(got["ryanpotat"], []string{"zonian"}) || !reflect.DeepEqual(got["other"], []string{"rm"}) || !reflect.DeepEqual(got["third"], []string{"x"}) {
		t.Fatalf("bypass params = %v", got)
	}

	a := &config.Upstream{URL: "a", Path: "zonian"}
	b := &config.Upstream{URL: "b", Path: "rm"}
	filtered := filterBypassed([]*config.Upstream{a, b}, []string{"zonian"})
	if len(filtered) != 1 || filtered[0] != b {
		t.Fatalf("filtered = %v", filtered)
	}
}

func TestUnsupportedFilters(t *testing.T) {
	a := &config.Upstream{URL: "a", Unsupported: []string{"SomeOne"}}
	b := &config.Upstream{URL: "b", Unsupported: []string{"instagram"}}
	if got := filterUnsupported([]*config.Upstream{a, b}, "someone"); len(got) != 1 || got[0] != b {
		t.Fatalf("filterUnsupported = %v", got)
	}
	if got := filterUnsupportedHostname([]*config.Upstream{a, b}, "www.instagram.com"); len(got) != 1 || got[0] != a {
		t.Fatalf("filterUnsupportedHostname = %v", got)
	}
	if got := filterUnsupported([]*config.Upstream{a}, ""); len(got) != 1 {
		t.Fatal("empty identifier should keep all upstreams")
	}
}

func TestReplaceParamsMergeAndApply(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/rm/user?chatterino-proxy-replace=instagram.com,/p/,/reels/,foo,,x", nil)
	parsed := parseReplaceParams(r)
	if parsed["instagram.com"]["/p/"] != "/reels/" || len(parsed["instagram.com"]) != 1 {
		t.Fatalf("parsed replace = %v", parsed)
	}

	static := map[string]map[string]string{"example.com": {"/a": "/b"}}
	merged := mergeReplaceMaps(static, parsed)
	if merged["example.com"]["/a"] != "/b" || merged["instagram.com"]["/p/"] != "/reels/" {
		t.Fatalf("merged = %v", merged)
	}
	static["example.com"]["/a"] = "/changed"
	if merged["example.com"]["/a"] != "/b" {
		t.Fatal("merge should copy the static map")
	}

	got := applyReplacesOnURL("https://www.instagram.com/p/XYZ?x=1", parsed)
	if want := "https://www.instagram.com/reels/XYZ?x=1"; got != want {
		t.Fatalf("applyReplacesOnURL = %q, want %q", got, want)
	}
}

func TestRemoveProxyParams(t *testing.T) {
	q := url.Values{"a": {"1", "2"}, "chatterino-proxy-upstream": {"x"}, "b": {"3"}}
	got := removeProxyParams(q)
	if !reflect.DeepEqual(got, url.Values{"a": {"1", "2"}, "b": {"3"}}) {
		t.Fatalf("removeProxyParams = %v", got)
	}
}

func TestBaseInstanceFields(t *testing.T) {
	cfg := config.NewConfig()
	cfg.InstanceConfig.Maintainer = "M"
	fields := baseInstanceFields(cfg)
	wantKeys := []string{"description", "maintainer", "message", "user_agent", "global_race", "heartbeat_interval", "timeout", "health_timeout"}
	if len(fields) != len(wantKeys) {
		t.Fatalf("fields = %v, want %d keys", fields, len(wantKeys))
	}
	for _, key := range wantKeys {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing field %q", key)
		}
	}
	if fields["maintainer"] != "M" || fields["user_agent"] != "chatterino-proxy/"+config.BuildVersion {
		t.Fatalf("field values = %v", fields)
	}
}

func TestWriteResponse(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"X-Upstream": {"kept"}, "Content-Length": {"9"}},
		Body:       io.NopCloser(strings.NewReader(`{"a":1}`)),
	}
	rec := httptest.NewRecorder()
	writeResponse(rec, resp, "https://up", time.Now().Add(-time.Millisecond))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Proxy-Instance") != "https://up" || rec.Header().Get("X-Upstream") != "kept" {
		t.Fatalf("response headers/code: %v %d", rec.Header(), rec.Code)
	}
	if !strings.HasSuffix(rec.Header().Get("X-Proxy-Time"), "ms") {
		t.Fatalf("X-Proxy-Time = %q", rec.Header().Get("X-Proxy-Time"))
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(rec.Body.String())), &got); err != nil {
		t.Fatalf("response body %q: %v", rec.Body.String(), err)
	}
	if got["a"] != float64(1) || got["proxy_instance"] != "https://up" {
		t.Fatalf("augmented body = %v", got)
	}
}
