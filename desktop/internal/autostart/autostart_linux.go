//go:build linux

package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type linuxManager struct {
	configPath string
}

// New returns the Linux XDG autostart desktop entry manager.
func New(configPath string) Manager {
	return &linuxManager{configPath: configPath}
}

func desktopEntryPath() (string, error) {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "autostart", "clipdav.desktop"), nil
}

func (m *linuxManager) IsEnabled() (bool, error) {
	p, err := desktopEntryPath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (m *linuxManager) Enable() error {
	p, err := desktopEntryPath()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	execCmd := fmt.Sprintf(`"%s"`, exe)
	if m.configPath != "" {
		execCmd = fmt.Sprintf(`"%s" -config "%s"`, exe, m.configPath)
	}

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=ClipDav
Comment=Minimal WebDAV Clipboard Sync
Exec=%s
Terminal=false
X-GNOME-Autostart-enabled=true
`, execCmd)
	return os.WriteFile(p, []byte(content), 0o644)
}

func (m *linuxManager) Disable() error {
	p, err := desktopEntryPath()
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
