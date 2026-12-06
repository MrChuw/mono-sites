package utils

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"proxy/internal/config"
)

func TestHopByHopHeaders(t *testing.T) {
	want := []string{"connection", "keep-alive", "proxy-connection", "transfer-encoding", "upgrade", "te", "trailer"}
	if len(HopByHopHeaders) != len(want) {
		t.Fatalf("HopByHopHeaders = %v, want %d entries", HopByHopHeaders, len(want))
	}
	for _, name := range want {
		if !HopByHopHeaders[name] {
			t.Errorf("%q should be hop-by-hop", name)
		}
	}
	for _, name := range []string{"content-type", "user-agent", "x-custom"} {
		if HopByHopHeaders[name] {
			t.Errorf("%q should not be hop-by-hop", name)
		}
	}
}

func TestStartHeartbeat(t *testing.T) {
	var fails atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fails.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cfg := config.NewConfig()
	cfg.InstanceConfig.HeartbeatInterval = 0.01
	up := &config.Upstream{URL: server.URL + "/rm", HealthEndpoint: "/health"}
	cfg.Services["rm"] = &config.ServiceConfig{Upstreams: []*config.Upstream{up}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go StartHeartbeat(ctx, cfg, server.Client())

	waitFor(t, "healthy", func() bool { return up.IsHealthy() })
	fails.Store(true)
	waitFor(t, "unhealthy", func() bool { return !up.IsHealthy() })
}

func waitFor(t *testing.T, what string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for upstream to become %s", what)
}
