package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"proxy/internal/config"
)

func TestHealthHandler(t *testing.T) {
	up := &config.Upstream{URL: "https://x/rm", Path: "zonian", Description: "Z", Metadata: map[string]any{"maintainer": "X"}}
	down := &config.Upstream{URL: "https://y/rm", Path: "other"}
	up.SetHealthAndLatency(true, 42*time.Millisecond)
	down.SetHealthAndLatency(false, 0)

	cfg := config.NewConfig()
	cfg.Services["rm"] = &config.ServiceConfig{Race: true, Upstreams: []*config.Upstream{up, down}}

	h := NewHandler(cfg, &http.Client{})
	rec := httptest.NewRecorder()
	h.HealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code/content type = %d/%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["status"] != "ok" {
		t.Fatalf("status = %v", payload["status"])
	}
	services, ok := payload["services"].(map[string]any)
	if !ok {
		t.Fatalf("services = %v", payload["services"])
	}
	rm, ok := services["rm"].(map[string]any)
	if !ok || rm["race_enabled"] != true || rm["total"] != float64(2) || rm["healthy"] != float64(1) {
		t.Fatalf("rm status = %v", rm)
	}
	upstreams, ok := rm["upstreams"].([]any)
	if !ok || len(upstreams) != 2 {
		t.Fatalf("upstreams = %v", rm["upstreams"])
	}
	for _, raw := range upstreams {
		u := raw.(map[string]any)
		if u["url"] == up.URL {
			if u["healthy"] != true || u["latency_ms"] != float64(42) || u["path"] != "zonian" || u["description"] != "Z" {
				t.Fatalf("healthy upstream = %v", u)
			}
			if metadata, ok := u["metadata"].(map[string]any); !ok || metadata["maintainer"] != "X" {
				t.Fatalf("metadata = %v", u["metadata"])
			}
			return
		}
		if u["url"] == down.URL && (u["healthy"] != false || u["latency_ms"] != float64(0)) {
			t.Fatalf("down upstream = %v", u)
		}
	}
	t.Fatal("neither upstream was reported")
}
