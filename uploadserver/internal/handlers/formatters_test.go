package handlers

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"uploadserver/internal/config"
)

func TestFormatters(t *testing.T) {
	for _, tc := range []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"}, {1023, "1023 B"}, {1024, "1.0 KB"}, {1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"}, {5 * 1024 * 1024, "5.0 MB"},
	} {
		if got := formatSize(tc.bytes); got != tc.want {
			t.Errorf("formatSize(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0m"}, {90 * time.Second, "1m"}, {25 * time.Hour, "1d 1h 0m"},
		{50 * time.Hour, "2d 2h 0m"}, {2 * time.Hour, "2h 0m"},
	} {
		if got := formatUptime(tc.d); got != tc.want {
			t.Errorf("formatUptime(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
	for _, tc := range []struct {
		ms   int64
		want string
	}{
		{0, "—"}, {-5, "—"}, {1500, "2s"}, {120000, "2m0s"}, {61000, "1m1s"},
	} {
		if got := formatMilliseconds(tc.ms); got != tc.want {
			t.Errorf("formatMilliseconds(%d) = %q, want %q", tc.ms, got, tc.want)
		}
	}
	if got := formatCount(1234567); got != "1234567" {
		t.Errorf("formatCount = %q", got)
	}
}

func TestIsLinkResolver(t *testing.T) {
	for _, ua := range []string{
		"chatterino-api-cache/1.0.0 link-resolver",
		"Chatterino-API-Cache/2.3.4 Link-Resolver",
	} {
		if !isLinkResolver(ua) {
			t.Errorf("%q should be a link resolver", ua)
		}
	}
	for _, ua := range []string{
		"", "chatterino-api-cache/1.0 link-resolver", "chatterino-api-cache/1.0.0", "curl/8",
	} {
		if isLinkResolver(ua) {
			t.Errorf("%q should not be a link resolver", ua)
		}
	}
}

func TestServeFileBParamSkipsCDNRedirect(t *testing.T) {
	setupService(t)
	seedServedFile(t, "abc123.txt", "content")
	h := ServeFileHandler(nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://i.example.com/abc123.txt?b=1", nil)
	req.Header.Set("X-Host-Type", "no-cache")
	h(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "content" {
		t.Fatalf("code/body = %d/%q, want the file served locally", rec.Code, rec.Body.String())
	}
}

func TestServeOpenGraphVideoAndEscaping(t *testing.T) {
	setupService(t)
	// System mime.types files can map .webm to audio/webm; pin the type so
	// the video tags and animated preview link are environment-independent.
	mime.AddExtensionType(".webm", "video/webm")
	config.ForwardedProto = "https"
	name := `weird"&<.webm`
	seedServedFile(t, name, "fake video")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://i.example.com/"+name, nil)
	req.Header.Set("User-Agent", "chatterino-api-cache/1.0.0 link-resolver")
	ServeFileHandler(nil)(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	for _, want := range []string{
		`<meta property="og:video"`,
		`<meta property="og:video:type" content="video/webm">`,
		`/preview/w/`,
		`&#34;`, `&lt;`, `&amp;`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("og page missing %q: %s", want, body)
		}
	}
}

func TestServeOpenGraphEscapesUserInput(t *testing.T) {
	setupService(t)
	// System mime.types files can map .webm to audio/webm; pin the type so
	// the og:video tags are emitted on every runner.
	mime.AddExtensionType(".webm", "video/webm")
	h := ServeFileHandler(nil)

	// The request Host and file name are reflected into the OG page. Quotes,
	// angle brackets and JS syntax used to reach the og:video attribute and
	// the window.location.replace string unescaped.
	host := `evil.example"><script>alert(1)</script>`
	name := `v";alert(1);.webm`
	seedServedFile(t, name, "fake video")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://i.example.com/"+name, nil)
	req.Host = host
	req.Header.Set("User-Agent", "chatterino-api-cache/1.0.0 link-resolver")
	h(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	body := rec.Body.String()

	if strings.Contains(body, `<script>alert(1)</script>`) || strings.Contains(body, `"><script>`) {
		t.Errorf("OG page contains raw injected markup: %s", body)
	}
	// HTML attributes use entity escaping; the JS redirect is a JSON string
	// literal, so quotes and angle brackets must be escaped in both contexts.
	for _, want := range []string{`&#34;`, `&lt;script&gt;`} {
		if !strings.Contains(body, want) {
			t.Errorf("OG page missing entity-escaped form %q: %s", want, body)
		}
	}
	target, err := json.Marshal("http://" + host + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if want := "window.location.replace(" + string(target) + ");"; !strings.Contains(body, want) {
		t.Errorf("JS redirect is not a safely escaped string literal; want %q in:\n%s", want, body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, `property="og:video" content=`) && strings.Contains(line, `";alert(1);`) {
			t.Errorf("og:video URL is not escaped: %s", line)
		}
	}
}

func TestServePreviewWithCanceledContext(t *testing.T) {
	setupService(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://i.example.com/preview/w/gone.webp", nil).WithContext(ctx)
	start := time.Now()
	ServeFileHandler(nil)(rec, req)
	if rec.Code != http.StatusNotFound || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("code = %d after %v, want an immediate 404", rec.Code, time.Since(start))
	}
}
