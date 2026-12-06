package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"proxy/internal/config"
)

func TestRootHandler(t *testing.T) {
	cfg := config.NewConfig()
	cfg.InstanceConfig.Maintainer = "M"
	cfg.Services["rm"] = &config.ServiceConfig{Upstreams: []*config.Upstream{{URL: "https://x/rm"}}}
	cfg.Services["link_resolver"] = &config.ServiceConfig{Upstreams: []*config.Upstream{{URL: "https://x/lr"}}}

	h := NewHandler(cfg, &http.Client{})
	rec := httptest.NewRecorder()
	h.RootHandler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code/content type = %d/%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["status"] != "proxy running" || got["maintainer"] != "M" || got["user_agent"] != "chatterino-proxy/"+config.BuildVersion {
		t.Fatalf("root payload = %v", got)
	}
	services, ok := got["services"].([]any)
	if !ok || len(services) != 2 {
		t.Fatalf("services = %v", got["services"])
	}
	seen := map[string]bool{}
	for _, name := range services {
		seen[name.(string)] = true
	}
	if !seen["rm"] || !seen["link_resolver"] {
		t.Fatalf("service list = %v", services)
	}
}
