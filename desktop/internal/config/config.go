package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultFileName        = "clipdav-latest.json"
	DefaultPollIntervalSec = 5
	DefaultMaxBytes        = 524288
	DefaultTimeoutSec      = 10
)

// Config holds the user configuration for ClipDav desktop clients.
type Config struct {
	WebDAVURL       string `json:"webdav_url"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	SecretKey       string `json:"secret_key"`
	DeviceID        string `json:"device_id"`
	PollIntervalSec int    `json:"poll_interval_sec"`
	MaxBytes        int    `json:"max_bytes"`
	TimeoutSec      int    `json:"timeout_sec"`
}

// DefaultPath returns the OS-specific default configuration file path.
func DefaultPath() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "ClipDav", "config.json"), nil
	}

	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "clipdav", "config.json"), nil
}

// DefaultConfig returns a template configuration with a generated device_id.
func DefaultConfig() Config {
	return Config{
		WebDAVURL:       "https://dav.jianguoyun.com/dav/ClipDav/",
		Username:        "",
		Password:        "",
		SecretKey:       "",
		DeviceID:        generateDeviceID(),
		PollIntervalSec: DefaultPollIntervalSec,
		MaxBytes:        DefaultMaxBytes,
		TimeoutSec:      DefaultTimeoutSec,
	}
}

func generateDeviceID() string {
	prefix := runtime.GOOS
	if prefix == "windows" {
		prefix = "win"
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "-00000001"
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

// EnsureConfig ensures a config file exists at path. If missing, it creates a template
// file and returns (cfg, true, nil). Otherwise it loads and returns (cfg, false, err).
func EnsureConfig(path string) (Config, bool, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		cfg := DefaultConfig()
		if err := Save(path, cfg); err != nil {
			return Config{}, false, err
		}
		return cfg, true, nil
	} else if err != nil {
		return Config{}, false, err
	}

	cfg, err := Load(path)
	if err != nil {
		return Config{}, false, err
	}
	return cfg, false, nil
}

// Load reads and normalizes a Config from path.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config JSON: %w", err)
	}
	cfg.Normalize()
	return cfg, nil
}

// Save writes cfg formatted as JSON to path, creating parent directories if needed.
func Save(path string, cfg Config) error {
	cfg.Normalize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// Normalize applies sane defaults and trims whitespace on fields.
func (c *Config) Normalize() {
	c.WebDAVURL = strings.TrimSpace(c.WebDAVURL)
	c.Username = strings.TrimSpace(c.Username)
	c.DeviceID = strings.TrimSpace(c.DeviceID)
	if c.DeviceID == "" {
		c.DeviceID = generateDeviceID()
	}
	if c.PollIntervalSec < 1 {
		c.PollIntervalSec = DefaultPollIntervalSec
	}
	if c.MaxBytes <= 0 {
		c.MaxBytes = DefaultMaxBytes
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = DefaultTimeoutSec
	}
}

// IsConfigured reports whether the user has provided usable WebDAV settings.
func (c Config) IsConfigured() bool {
	if c.WebDAVURL == "" {
		return false
	}
	if c.WebDAVURL == "https://dav.jianguoyun.com/dav/ClipDav/" && c.Username == "" && c.Password == "" {
		return false
	}
	u, err := url.Parse(c.WebDAVURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return true
}

// ResolveEndpointURL resolves the target JSON file URL from WebDAVURL.
func (c Config) ResolveEndpointURL() (string, error) {
	raw := strings.TrimSpace(c.WebDAVURL)
	if raw == "" {
		return "", errors.New("webdav_url is empty")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid webdav_url: %q", raw)
	}
	if strings.HasSuffix(raw, "/") {
		return raw + DefaultFileName, nil
	}
	lastSeg := ""
	if idx := strings.LastIndex(u.Path, "/"); idx >= 0 {
		lastSeg = u.Path[idx+1:]
	} else {
		lastSeg = u.Path
	}
	if !strings.HasSuffix(strings.ToLower(lastSeg), ".json") {
		return raw + "/" + DefaultFileName, nil
	}
	return raw, nil
}
