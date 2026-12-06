package umami

import (
	"net/http/httptest"
	"testing"
	"time"

	"uploadserver/internal/config"
	"uploadserver/internal/db"
)

func TestBuildUmamiData(t *testing.T) {
	r := httptest.NewRequest("POST", "/upload?tags=a,b", nil)
	r.Header.Set("User-Agent", "ShareX/1")
	r.Header.Set("X-Name", "folder")
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

	data := BuildUmamiData(r, "alice",
		WithUploadMeta(r),
		WithFilename("pic.png"),
		WithNewOwner("bob"),
		WithCreatedBy("alice"),
		WithNewRole(db.RoleVIP),
		WithUploadedAt(when),
	)
	want := map[string]any{
		"owner":       "alice",
		"client_app":  "ShareX/1",
		"scope":       "folder",
		"tags":        "a,b",
		"filename":    "pic.png",
		"new_owner":   "bob",
		"created_by":  "alice",
		"new_role":    string(db.RoleVIP),
		"uploaded_at": when.Format(time.RFC3339),
	}
	for key, value := range want {
		if data[key] != value {
			t.Errorf("%s = %v, want %v", key, data[key], value)
		}
	}
	if len(data) != len(want) {
		t.Fatalf("data = %v, want exactly %v", data, want)
	}

	later := BuildUmamiData(r, "alice", WithNewOwner("bob"), WithNewOwner("carol"))
	if later["new_owner"] != "carol" {
		t.Fatalf("later options should overwrite earlier ones: %v", later)
	}

	empty := httptest.NewRequest("GET", "/", nil)
	got := BuildUmamiData(empty, "", WithFilename(""), WithUploadedAt(time.Time{}),
		WithNewOwner(""), WithCreatedBy(""), WithNewRole(""), WithUploadMeta(empty))
	if len(got) != 0 {
		t.Fatalf("blank values should be omitted: %v", got)
	}
}

func TestGetDeterministicUserAgent(t *testing.T) {
	const custom = "Mozilla/5.0 (Custom Client)"
	if got := getDeterministicUserAgent(custom, "alice"); got != custom {
		t.Fatalf("normal UA = %q, want it unchanged", got)
	}
	for _, ua := range []string{"curl/8.0", "PostmanRuntime/7.0", "go-http-client/1.1", "CURL/8"} {
		got := getDeterministicUserAgent(ua, "alice")
		if got == "" || got == ua {
			t.Errorf("%q was not replaced: %q", ua, got)
		}
	}
	if a, b := getDeterministicUserAgent("curl", "alice"), getDeterministicUserAgent("curl", "alice"); a != b {
		t.Fatalf("same owner produced different UAs: %q / %q", a, b)
	}
	if a, b := getDeterministicUserAgent("curl", "alice"), getDeterministicUserAgent("curl", "bob"); a == b {
		t.Fatalf("different owners produced the same UA: %q", a)
	}
	if a, b := getDeterministicUserAgent("", ""), getDeterministicUserAgent("", "someone"); a == b {
		t.Fatalf("empty owner should use the fallback template: %q / %q", a, b)
	}
}

func TestNewInstanceDisabledWithoutConfig(t *testing.T) {
	url, id, host := config.UmamiURLBase, config.UmamiWebsiteID, config.UmamiHostname
	t.Cleanup(func() {
		config.UmamiURLBase, config.UmamiWebsiteID, config.UmamiHostname = url, id, host
	})
	config.UmamiURLBase, config.UmamiWebsiteID, config.UmamiHostname = "", "", ""

	inst := NewInstance()
	if inst == nil || inst.enabled {
		t.Fatalf("instance should be disabled without config: %+v", inst)
	}
}
