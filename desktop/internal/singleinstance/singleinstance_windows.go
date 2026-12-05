//go:build windows

package singleinstance

import (
	"errors"
	"syscall"
	"unsafe"
)

const errorAlreadyExists = 183

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procCloseHandle  = kernel32.NewProc("CloseHandle")
)

// Guard holds the OS single-instance lock.
type Guard struct {
	handle uintptr
}

// Acquire ensures only one ClipDav instance runs per user session.
func Acquire() (*Guard, error) {
	name, _ := syscall.UTF16PtrFromString(`Local\ClipDavSingleInstance`)
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return nil, err
	}
	if errno, ok := err.(syscall.Errno); ok && errno == errorAlreadyExists {
		procCloseHandle.Call(h)
		return nil, errors.New("ClipDav is already running")
	}
	return &Guard{handle: h}, nil
}

// Release frees the single-instance lock.
func (g *Guard) Release() {
	if g != nil && g.handle != 0 {
		procCloseHandle.Call(g.handle)
		g.handle = 0
	}
}
