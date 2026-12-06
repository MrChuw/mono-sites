package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxy/internal/config"
)

func TestRMHandlerNoService(t *testing.T) {
	h := NewHandler(config.NewConfig(), &http.Client{})
	rec := httptest.NewRecorder()
	h.RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/someone", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Service 'rm' not found") {
		t.Fatalf("code/body = %d/%q", rec.Code, rec.Body.String())
	}
}

func TestRMHandlerUnsupportedAndNoHealthy(t *testing.T) {
	up := &config.Upstream{URL: "https://x/rm", Path: "x", Unsupported: []string{"SomeOne"}, Healthy: true}
	cfg := config.NewConfig()
	cfg.Services["rm"] = &config.ServiceConfig{Upstreams: []*config.Upstream{up}}
	h := NewHandler(cfg, &http.Client{})

	rec := httptest.NewRecorder()
	h.RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/someone", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "All upstreams unsupported for user 'someone'") {
		t.Fatalf("code/body = %d/%q", rec.Code, rec.Body.String())
	}

	up.Unsupported = nil
	up.SetHealthAndLatency(false, 0)
	rec = httptest.NewRecorder()
	h.RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/someone", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "No healthy upstreams available for 'rm'") {
		t.Fatalf("code/body = %d/%q", rec.Code, rec.Body.String())
	}
}

func TestRMHandlerForwardsAndAugments(t *testing.T) {
	var path, query, agent, method, body, custom string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query, agent, method, custom = r.URL.Path, r.URL.RawQuery, r.Header.Get("User-Agent"), r.Method, r.Header.Get("X-Custom")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("X-Upstream", "kept")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	cfg := config.NewConfig()
	cfg.InstanceConfig.UserAgent = "test-ua/1"
	up := &config.Upstream{URL: server.URL, Path: "zonian", Healthy: true}
	cfg.Services["rm"] = &config.ServiceConfig{Upstreams: []*config.Upstream{up}}

	req := httptest.NewRequest(http.MethodPost, "/rm/RyanPotat?chatterino-proxy-upstream=zonian&b=2&a=1", strings.NewReader("body"))
	req.Header.Set("User-Agent", "evil")
	req.Header.Set("X-Custom", "keep")
	rec := httptest.NewRecorder()
	NewHandler(cfg, server.Client()).RMHandler(rec, req)

	if rec.Code != http.StatusOK || rec.Header().Get("X-Proxy-Instance") != server.URL || rec.Header().Get("X-Upstream") != "kept" {
		t.Fatalf("code/headers = %d/%v", rec.Code, rec.Header())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["ok"] != true || got["proxy_instance"] != server.URL {
		t.Fatalf("body = %v", got)
	}
	if path != "/ryanpotat" || query != "a=1&b=2" || agent != "test-ua/1" || method != http.MethodPost || body != "body" || custom != "keep" {
		t.Fatalf("forwarded = path %q query %q ua %q method %q body %q custom %q", path, query, agent, method, body, custom)
	}
}

func TestRMHandlerRetriesAndFallsBack(t *testing.T) {
	var badCalls atomic.Int64
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"winner":"good"}`))
	}))
	defer good.Close()

	first := &config.Upstream{URL: bad.URL, Path: "bad", Healthy: true}
	second := &config.Upstream{URL: good.URL, Path: "good", Healthy: true}
	cfg := config.NewConfig()
	cfg.Services["rm"] = &config.ServiceConfig{Upstreams: []*config.Upstream{first, second}}
	h := NewHandler(cfg, &http.Client{})

	// Sequential mode tries the failing upstream and then succeeds on the next.
	rec := httptest.NewRecorder()
	h.RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/user", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"winner":"good"`) || badCalls.Load() != 1 {
		t.Fatalf("code/body/badCalls = %d/%q/%d", rec.Code, rec.Body.String(), badCalls.Load())
	}

	// An explicitly selected but unhealthy upstream falls back to the others.
	first.SetHealthAndLatency(false, 0)
	rec = httptest.NewRecorder()
	h.RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/user?chatterino-proxy-upstream=bad", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"winner":"good"`) {
		t.Fatalf("fallback code/body = %d/%q", rec.Code, rec.Body.String())
	}
}

func TestRMHandlerRacePicksFastUpstream(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.Write([]byte(`{"winner":"slow"}`))
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"winner":"fast"}`))
	}))
	defer fast.Close()

	cfg := config.NewConfig()
	cfg.Services["rm"] = &config.ServiceConfig{
		Race:      true,
		Upstreams: []*config.Upstream{{URL: slow.URL, Healthy: true}, {URL: fast.URL, Healthy: true}},
	}
	rec := httptest.NewRecorder()
	NewHandler(cfg, &http.Client{}).RMHandler(rec, httptest.NewRequest(http.MethodGet, "/rm/user", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Proxy-Instance") != fast.URL || !strings.Contains(rec.Body.String(), `"winner":"fast"`) {
		t.Fatalf("race result = %d/%q/%q", rec.Code, rec.Header().Get("X-Proxy-Instance"), rec.Body.String())
	}
}
