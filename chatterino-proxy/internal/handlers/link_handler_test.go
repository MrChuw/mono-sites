package handlers

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxy/internal/config"
)

func resetLinkCache(t *testing.T) {
	t.Helper()
	clear := func() {
		globalLinkCache.Range(func(key, _ any) bool {
			globalLinkCache.Delete(key)
			return true
		})
	}
	clear()
	t.Cleanup(clear)
}

func TestLinkResolverNoServiceAndNoHealthy(t *testing.T) {
	resetLinkCache(t)
	h := NewHandler(config.NewConfig(), &http.Client{})

	rec := httptest.NewRecorder()
	h.LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, "/link_resolver?url=https%3A%2F%2Fexample.com", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Service 'link_resolver' not found") {
		t.Fatalf("code/body = %d/%q", rec.Code, rec.Body.String())
	}

	cfg := config.NewConfig()
	cfg.Services["link_resolver"] = &config.ServiceConfig{Upstreams: []*config.Upstream{
		{URL: "https://x/lr", Healthy: false},
	}}
	rec = httptest.NewRecorder()
	NewHandler(cfg, &http.Client{}).LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, "/link_resolver?url=https%3A%2F%2Fexample.com", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 for application-level failure", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["status"] != float64(500) || !strings.Contains(got["message"].(string), "No healthy upstreams") {
		t.Fatalf("body = %v", got)
	}
}

func TestLinkResolverSuccessAndCache(t *testing.T) {
	resetLinkCache(t)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.URL.Query().Get("url"); got != url.QueryEscape("https://example.com/page") {
			t.Errorf("upstream url param = %q", got)
		}
		w.Write([]byte(`{"link":"https://replaced.example/page"}`))
	}))
	defer server.Close()

	cfg := config.NewConfig()
	cfg.InstanceConfig.UserAgent = "link-test/1"
	up := &config.Upstream{URL: server.URL + "/lr", Healthy: true}
	cfg.Services["link_resolver"] = &config.ServiceConfig{Upstreams: []*config.Upstream{up}}
	h := NewHandler(cfg, server.Client())

	target := "/link_resolver?url=" + url.QueryEscape("https://example.com/page")
	rec := httptest.NewRecorder()
	h.LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Proxy-Instance") != up.URL {
		t.Fatalf("code/headers = %d/%v", rec.Code, rec.Header())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["link"] != "https://replaced.example/page" || got["proxy_instance"] != up.URL {
		t.Fatalf("body = %v", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", calls.Load())
	}

	// The identical request is served from the link cache without an upstream call.
	rec = httptest.NewRecorder()
	h.LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK || calls.Load() != 1 || !strings.Contains(rec.Body.String(), `"link":"https://replaced.example/page"`) {
		t.Fatalf("cached result = %d/%q, calls %d", rec.Code, rec.Body.String(), calls.Load())
	}
}

func TestLinkResolverReplaceRestoresOriginalLink(t *testing.T) {
	resetLinkCache(t)
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Query().Get("url")
		w.Write([]byte(`{"link":"https://example.com/reel/1"}`))
	}))
	defer server.Close()

	cfg := config.NewConfig()
	up := &config.Upstream{
		URL:     server.URL + "/lr",
		Healthy: true,
		Replace: map[string]map[string]string{"example.com": {"/p/": "/reel/"}},
	}
	cfg.Services["link_resolver"] = &config.ServiceConfig{Upstreams: []*config.Upstream{up}}

	original := "https://example.com/p/1"
	target := "/link_resolver?url=" + url.QueryEscape(original) + "&chatterino-proxy-replace=example.com,/p/,/reel/"
	rec := httptest.NewRecorder()
	NewHandler(cfg, server.Client()).LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	if seen != url.QueryEscape("https://example.com/reel/1") {
		t.Fatalf("upstream saw %q, want replaced URL", seen)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["link"] != original {
		t.Fatalf("link = %v, want the original URL", got["link"])
	}
}

func TestLinkResolverUnsupportedHostname(t *testing.T) {
	resetLinkCache(t)
	cfg := config.NewConfig()
	cfg.Services["link_resolver"] = &config.ServiceConfig{Upstreams: []*config.Upstream{
		{URL: "https://x/lr", Healthy: true, Unsupported: []string{"instagram"}},
	}}
	rec := httptest.NewRecorder()
	NewHandler(cfg, &http.Client{}).LinkResolverHandler(rec, httptest.NewRequest(http.MethodGet, "/link_resolver?url="+url.QueryEscape("https://www.instagram.com/p/1"), nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "No upstream supports domain 'www.instagram.com'") {
		t.Fatalf("code/body = %d/%q", rec.Code, rec.Body.String())
	}
}

func TestIsLinkResolverSuccess(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantOK  bool
		wantWhy string
	}{
		{"http error", 500, `{}`, false, "status 500"},
		{"app error with message", 200, `{"status":500,"message":"broken"}`, false, "status 500: broken"},
		{"app error without message", 200, `{"status":503}`, false, "status 503"},
		{"ok json", 200, `{"link":"x"}`, true, ""},
		{"ok non-json", 200, `plain`, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, why := isLinkResolverSuccess(tc.status, []byte(tc.body))
			if ok != tc.wantOK || why != tc.wantWhy {
				t.Fatalf("isLinkResolverSuccess = %v/%q, want %v/%q", ok, why, tc.wantOK, tc.wantWhy)
			}
		})
	}
}

func TestLinkResolverPureHelpers(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/link_resolver?chatterino-proxy-upstream=a&b=2&a=1", nil)
	if got := buildCacheKey("https://x", req); got != "https://x|a=1&b=2" {
		t.Fatalf("buildCacheKey = %q", got)
	}
	if got := buildCacheKey("", req); got != "" {
		t.Fatalf("empty cache key = %q", got)
	}
	if n := extractSizeLimitFromBody([]byte(`{"message":"Image too large (>8 MB)"}`)); n != 8 {
		t.Fatalf("size limit = %d, want 8", n)
	}
	if n := extractSizeLimitFromBody([]byte(`{"message":"nope"}`)); n != -1 {
		t.Fatalf("size limit = %d, want -1", n)
	}
	withLimit := &linkRaceResult{body: []byte(`{"message":"too large (>16 MB)"}`)}
	withoutLimit := &linkRaceResult{body: []byte(`{"message":"other"}`)}
	if pickBetterErrorResp(withoutLimit, withLimit) != withLimit || pickBetterErrorResp(withLimit, withoutLimit) != withLimit {
		t.Fatal("pickBetterErrorResp should prefer the larger reported limit")
	}
	for _, value := range []string{"true", "1", " YES "} {
		r := httptest.NewRequest(http.MethodGet, "/link_resolver?chatterino-proxy-fallback="+url.QueryEscape(value), nil)
		if !isFallbackEnabled(r) {
			t.Errorf("fallback %q should be enabled", value)
		}
	}
	if isFallbackEnabled(httptest.NewRequest(http.MethodGet, "/link_resolver", nil)) {
		t.Fatal("fallback should be disabled by default")
	}
}

func TestWriteLinkResolverResponseRestoresOriginal(t *testing.T) {
	rec := httptest.NewRecorder()
	writeLinkResolverResponse(rec, http.Header{"X-Keep": {"yes"}}, http.StatusOK,
		[]byte(`{"link":"https://replaced"}`), "https://up", time.Now().Add(-time.Millisecond),
		"https://original", false)
	if !strings.Contains(rec.Body.String(), `"link":"https://replaced"`) {
		t.Fatalf("without restore: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	writeLinkResolverResponse(rec, http.Header{}, http.StatusOK,
		[]byte(`{"link":"https://replaced"}`), "https://up", time.Now().Add(-time.Millisecond),
		"https://original", true)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["link"] != "https://original" {
		t.Fatalf("restored link = %v", got["link"])
	}
}

func TestExtractDecompressedBody(t *testing.T) {
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write([]byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	resp := &http.Response{
		Header: http.Header{"Content-Encoding": {"gzip"}},
		Body:   io.NopCloser(bytes.NewReader(compressed.Bytes())),
	}
	body, err := extractDecompressedBody(resp)
	if err != nil || string(body) != `{"ok":true}` {
		t.Fatalf("body = %q, err = %v", body, err)
	}
}
