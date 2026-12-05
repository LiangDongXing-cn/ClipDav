//go:build linux

package singleinstance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Guard holds the OS single-instance file lock.
type Guard struct {
	file *os.File
}

// Acquire ensures only one ClipDav instance runs per user session.
func Acquire() (*Guard, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	lockPath := filepath.Join(dir, fmt.Sprintf("clipdav-%d.lock", os.Getuid()))
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("ClipDav is already running")
	}
	return &Guard{file: f}, nil
}

// Release frees the single-instance lock.
func (g *Guard) Release() {
	if g != nil && g.file != nil {
		_ = syscall.Flock(int(g.file.Fd()), syscall.LOCK_UN)
		_ = g.file.Close()
		g.file = nil
	}
}
