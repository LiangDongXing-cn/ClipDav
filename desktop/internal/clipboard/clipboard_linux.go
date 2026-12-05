//go:build linux

package clipboard

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"clipdav/internal/crypto"
)

type linuxBackend int

const (
	backendNone linuxBackend = iota
	backendWayland
	backendXclip
	backendXsel
)

type linuxClipboard struct {
	mu      sync.Mutex
	backend linuxBackend
}

// New returns the Linux clipboard implementation supporting Wayland and X11.
func New() Clipboard {
	return &linuxClipboard{backend: detectBackend()}
}

func detectBackend() linuxBackend {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			if _, err := exec.LookPath("wl-copy"); err == nil {
				return backendWayland
			}
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if _, err := exec.LookPath("xclip"); err == nil {
			return backendXclip
		}
		if _, err := exec.LookPath("xsel"); err == nil {
			return backendXsel
		}
	}
	return backendNone
}

func (l *linuxClipboard) ReadText() (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	var cmd *exec.Cmd
	switch l.backend {
	case backendWayland:
		cmd = exec.Command("wl-paste", "--no-newline", "--type", "text/plain")
	case backendXclip:
		cmd = exec.Command("xclip", "-selection", "clipboard", "-o")
	case backendXsel:
		cmd = exec.Command("xsel", "--clipboard", "--output")
	default:
		return "", errors.New("no clipboard helper found (install wl-clipboard for Wayland or xclip/xsel for X11)")
	}

	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		// Empty or non-text clipboard frequently exits non-zero on wl-paste / xclip.
		return "", nil
	}
	return out.String(), nil
}

func (l *linuxClipboard) WriteText(text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var cmd *exec.Cmd
	switch l.backend {
	case backendWayland:
		cmd = exec.Command("wl-copy", "--type", "text/plain;charset=utf-8")
	case backendXclip:
		cmd = exec.Command("xclip", "-selection", "clipboard", "-i")
	case backendXsel:
		cmd = exec.Command("xsel", "--clipboard", "--input")
	default:
		return errors.New("no clipboard helper found (install wl-clipboard for Wayland or xclip/xsel for X11)")
	}

	cmd.Stdin = bytes.NewBufferString(text)
	// Critical for xclip/wl-copy: background daemon inherits descriptors if non-nil, hanging Run().
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}

func (l *linuxClipboard) Watch(ctx context.Context, onChange func()) error {
	if l.backend == backendNone {
		<-ctx.Done()
		return errors.New("no clipboard helper found (install wl-clipboard or xclip)")
	}

	if l.backend == backendWayland {
		if err := l.watchWayland(ctx, onChange); err == nil || ctx.Err() != nil {
			return nil
		}
	}

	// X11 / fallback polling
	lastHash := ""
	if cur, err := l.ReadText(); err == nil {
		lastHash = crypto.SHA256Hex(cur)
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			cur, err := l.ReadText()
			if err != nil {
				continue
			}
			h := crypto.SHA256Hex(cur)
			if h != lastHash {
				lastHash = h
				if onChange != nil {
					onChange()
				}
			}
		}
	}
}

func (l *linuxClipboard) watchWayland(ctx context.Context, onChange func()) error {
	cmd := exec.CommandContext(ctx, "wl-paste", "--type", "text/plain", "--watch", "sh", "-c", "printf x")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	buf := make([]byte, 64)
	for {
		n, err := stdout.Read(buf)
		if n > 0 && onChange != nil {
			onChange()
		}
		if err != nil {
			_ = cmd.Wait()
			return err
		}
	}
}
