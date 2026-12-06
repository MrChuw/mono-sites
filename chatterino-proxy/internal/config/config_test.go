package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNewConfigDefaults(t *testing.T) {
	c := NewConfig()
	if got, want := c.InstanceConfig.UserAgent, "chatterino-proxy/"+BuildVersion; got != want {
		t.Fatalf("user agent = %q, want %q", got, want)
	}
	if c.InstanceConfig.HeartbeatInterval != 30 || c.InstanceConfig.Timeout != 30 || c.InstanceConfig.HealthTimeout != 5 {
		t.Fatalf("timeouts = %v/%v/%v, want 30/30/5", c.InstanceConfig.HeartbeatInterval, c.InstanceConfig.Timeout, c.InstanceConfig.HealthTimeout)
	}
	if c.InstanceConfig.Race {
		t.Fatal("race should default to false")
	}
	if c.Services == nil || len(c.Services) != 0 {
		t.Fatalf("services = %v, want empty non-nil map", c.Services)
	}
}

func TestLoadInstanceOverrides(t *testing.T) {
	path := writeTestConfig(t, `{"instance":{"maintainer":"M","message":"Hi","url":"https://x","description":"desc","userAgent":"custom/1","heartbeatInterval":12,"timeout":7.5,"healthTimeout":2.5,"race":true}}`)
	c := NewConfig()
	if err := c.Load(path); err != nil {
		t.Fatal(err)
	}
	got := c.InstanceConfig
	if got.Maintainer != "M" || got.Message != "Hi" || got.URL != "https://x" || got.Description != "desc" || got.UserAgent != "custom/1" {
		t.Fatalf("string overrides not applied: %+v", got)
	}
	if got.HeartbeatInterval != 12 || got.Timeout != 7.5 || got.HealthTimeout != 2.5 || !got.Race {
		t.Fatalf("numeric/bool overrides not applied: %+v", got)
	}
}

func TestLoadInstanceKeepsDefaultsForBlankValues(t *testing.T) {
	path := writeTestConfig(t, `{"instance":{"maintainer":"only","userAgent":"","heartbeatInterval":0,"timeout":-1,"healthTimeout":-2}}`)
	c := NewConfig()
	c.InstanceConfig.Race = true
	if err := c.Load(path); err != nil {
		t.Fatal(err)
	}
	got := c.InstanceConfig
	if got.Maintainer != "only" || got.UserAgent != "chatterino-proxy/"+BuildVersion {
		t.Fatalf("user agent/blank override handling wrong: %+v", got)
	}
	if got.HeartbeatInterval != 30 || got.Timeout != 30 || got.HealthTimeout != 5 {
		t.Fatalf("zero/negative values should keep defaults: %+v", got)
	}
	// Race is assigned unconditionally, even when omitted from the JSON.
	if got.Race {
		t.Fatal("omitted race should reset to false")
	}
}

func TestLoadIgnoresMalformedInstance(t *testing.T) {
	path := writeTestConfig(t, `{"instance":42,"rmInstances":{"https://x/rm":{"path":"x"}}}`)
	c := NewConfig()
	if err := c.Load(path); err != nil {
		t.Fatal(err)
	}
	if c.InstanceConfig.Maintainer != "" || c.InstanceConfig.UserAgent != "chatterino-proxy/"+BuildVersion {
		t.Fatalf("malformed instance should keep defaults: %+v", c.InstanceConfig)
	}
	if _, ok := c.Services["rm"]; !ok {
		t.Fatal("services should still load when instance block is malformed")
	}
}

func TestLoadServiceShape(t *testing.T) {
	path := writeTestConfig(t, `{
		"instance":{"race":true},
		"rmInstances":{"race":false,"https://logs.example/rm":{"path":"zonian","health":"/health","description":"Z","unsupported":["someone",42],"replace":{"instagram.com":{"/p/":"/reel/"}},"maintainer":"X"}},
		"link_resolverInstances":{"https://link.example/lr":{"path":"lr"}},
		"other":{"not":"a service"}
	}`)
	c := NewConfig()
	if err := c.Load(path); err != nil {
		t.Fatal(err)
	}
	if len(c.Services) != 2 {
		t.Fatalf("services = %v, want rm and link_resolver", c.Services)
	}
	rm := c.Services["rm"]
	if rm == nil || rm.Race {
		t.Fatalf("rm service race should be false: %+v", rm)
	}
	if len(rm.Upstreams) != 1 {
		t.Fatalf("rm upstreams = %d, want 1", len(rm.Upstreams))
	}
	up := rm.Upstreams[0]
	if up.URL != "https://logs.example/rm" || up.Path != "zonian" || up.HealthEndpoint != "/health" || up.Description != "Z" {
		t.Fatalf("upstream fields wrong: %+v", up)
	}
	if !up.IsHealthy() || up.GetLatency() != 0 {
		t.Fatalf("new upstream should start healthy with zero latency: %+v", up)
	}
	if len(up.Unsupported) != 1 || up.Unsupported[0] != "someone" {
		t.Fatalf("unsupported = %v, want only the string entry", up.Unsupported)
	}
	if up.Replace["instagram.com"]["/p/"] != "/reel/" {
		t.Fatalf("replace = %v", up.Replace)
	}
	if up.Metadata["maintainer"] != "X" {
		t.Fatalf("extra metadata should be preserved: %v", up.Metadata)
	}
	if link := c.Services["link_resolver"]; link == nil || !link.Race {
		t.Fatalf("link service should inherit global race: %+v", link)
	}
}

func TestLoadErrorsLeaveConfigUntouched(t *testing.T) {
	c := NewConfig()
	if err := c.Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing config file should error")
	}
	if err := c.Load(writeTestConfig(t, `{not json`)); err == nil {
		t.Fatal("malformed JSON should error")
	}
	if len(c.Services) != 0 || c.InstanceConfig.Maintainer != "" {
		t.Fatalf("failed loads changed the config: %+v", c)
	}
}

func TestUpstreamHealthAccessors(t *testing.T) {
	up := &Upstream{URL: "https://x/rm", Healthy: true}
	if !up.IsHealthy() {
		t.Fatal("loaded upstream should start healthy")
	}
	up.SetHealthAndLatency(false, 42*time.Millisecond)
	if up.IsHealthy() || up.GetLatency() != 42*time.Millisecond {
		t.Fatalf("health/latency = %v/%v", up.IsHealthy(), up.GetLatency())
	}
	up.SetHealthAndLatency(true, 0)
	if !up.IsHealthy() || up.GetLatency() != 0 {
		t.Fatalf("health/latency = %v/%v", up.IsHealthy(), up.GetLatency())
	}
}

func TestUpstreamGetCheckURL(t *testing.T) {
	cases := []struct {
		name string
		up   *Upstream
		want string
	}{
		{"absolute health", &Upstream{URL: "https://x/rm", HealthEndpoint: "https://y/status"}, "https://y/status"},
		{"relative health", &Upstream{URL: "https://x/rm/", HealthEndpoint: "health"}, "https://x/health"},
		{"relative health with slash", &Upstream{URL: "https://x/rm", HealthEndpoint: "/health"}, "https://x/health"},
		{"no health endpoint", &Upstream{URL: "https://x/rm/", HealthEndpoint: ""}, "https://x/rm"},
		{"no health strips placeholder", &Upstream{URL: "https://x/r/%1", HealthEndpoint: ""}, "https://x/r/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.up.GetCheckURL(); got != tc.want {
				t.Fatalf("GetCheckURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetServicesShallowCopy(t *testing.T) {
	c := NewConfig()
	delete(c.Services, "rm")
	c.Services["rm"] = &ServiceConfig{}
	copied := c.GetServices()
	delete(copied, "rm")
	if _, ok := c.Services["rm"]; !ok {
		t.Fatal("deleting from the returned map changed the config")
	}
}
