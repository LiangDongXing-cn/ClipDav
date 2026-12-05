package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveEndpointURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://dav.jianguoyun.com/dav/MyClip/", "https://dav.jianguoyun.com/dav/MyClip/clipdav-latest.json"},
		{"https://dav.jianguoyun.com/dav/MyClip", "https://dav.jianguoyun.com/dav/MyClip/clipdav-latest.json"},
		{"https://dav.example.com", "https://dav.example.com/clipdav-latest.json"},
		{"https://dav.example.com/clip/custom.json", "https://dav.example.com/clip/custom.json"},
		{"https://dav.example.com/clip/custom.JSON", "https://dav.example.com/clip/custom.JSON"},
	}
	for _, tc := range cases {
		cfg := Config{WebDAVURL: tc.in}
		got, err := cfg.ResolveEndpointURL()
		if err != nil {
			t.Fatalf("ResolveEndpointURL(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ResolveEndpointURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEnsureConfigAndLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "config.json")

	cfg, created, err := EnsureConfig(p)
	if err != nil {
		t.Fatalf("EnsureConfig create failed: %v", err)
	}
	if !created {
		t.Fatalf("expected created=true on first call")
	}
	if cfg.DeviceID == "" || cfg.PollIntervalSec != DefaultPollIntervalSec {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
	if cfg.IsConfigured() {
		t.Fatalf("default template should not be treated as configured")
	}

	cfg.WebDAVURL = "https://dav.example.com/clip"
	cfg.Username = "alice"
	cfg.Password = "secret"
	if err := Save(p, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, created2, err := EnsureConfig(p)
	if err != nil {
		t.Fatalf("EnsureConfig reload failed: %v", err)
	}
	if created2 {
		t.Fatalf("expected created=false on second call")
	}
	if !loaded.IsConfigured() {
		t.Fatalf("expected loaded config to be configured")
	}
	if !strings.HasPrefix(loaded.DeviceID, "win-") && !strings.HasPrefix(loaded.DeviceID, "linux-") && !strings.HasPrefix(loaded.DeviceID, "darwin-") {
		t.Logf("device id = %s", loaded.DeviceID)
	}
}
