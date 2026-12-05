//go:build windows

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"clipdav/internal/config"
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keySetValue     = 0x0002
	regSZ           = 1
	runSubKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName       = "ClipDav"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

type winManager struct {
	configPath string
}

// New returns the Windows Registry Run-key autostart manager.
func New(configPath string) Manager {
	return &winManager{configPath: configPath}
}

func (m *winManager) IsEnabled() (bool, error) {
	subKey, _ := syscall.UTF16PtrFromString(runSubKey)
	valName, _ := syscall.UTF16PtrFromString(valueName)

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return false, nil
	}
	defer procRegCloseKey.Call(hKey)

	var dataLen uint32
	r, _, _ = procRegQueryValueEx.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, 0, 0, uintptr(unsafe.Pointer(&dataLen)))
	return r == 0 && dataLen > 0, nil
}

func (m *winManager) Enable() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf(`"%s"`, exe)
	if m.configPath != "" {
		defPath, err := config.DefaultPath()
		if err != nil || !strings.EqualFold(filepath.Clean(m.configPath), filepath.Clean(defPath)) {
			cmd = fmt.Sprintf(`"%s" -config "%s"`, exe, m.configPath)
		}
	}

	subKey, _ := syscall.UTF16PtrFromString(runSubKey)
	valName, _ := syscall.UTF16PtrFromString(valueName)

	var hKey uintptr
	r, _, err := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return fmt.Errorf("RegOpenKeyExW failed (%d): %w", r, err)
	}
	defer procRegCloseKey.Call(hKey)

	u16, _ := syscall.UTF16FromString(cmd)
	byteLen := uintptr(len(u16) * 2)
	r, _, err = procRegSetValueExW.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, regSZ, uintptr(unsafe.Pointer(&u16[0])), byteLen)
	if r != 0 {
		return fmt.Errorf("RegSetValueExW failed (%d): %w", r, err)
	}
	return nil
}

func (m *winManager) Disable() error {
	subKey, _ := syscall.UTF16PtrFromString(runSubKey)
	valName, _ := syscall.UTF16PtrFromString(valueName)

	var hKey uintptr
	r, _, err := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return nil
	}
	defer procRegCloseKey.Call(hKey)

	r, _, err = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
	if r != 0 && r != 2 { // ERROR_FILE_NOT_FOUND == 2
		return fmt.Errorf("RegDeleteValueW failed (%d): %w", r, err)
	}
	return nil
}
