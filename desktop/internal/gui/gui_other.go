//go:build !windows

package gui

import "errors"

// RunSettings is only supported on Windows.
func RunSettings(cfgPath string) error {
	return errors.New("desktop settings GUI is only supported on Windows")
}

// LaunchProcess is a no-op on non-Windows platforms.
func LaunchProcess(cfgPath string) error {
	return nil
}

// LaunchServiceProcess is a no-op on non-Windows platforms.
func LaunchServiceProcess(cfgPath string) error {
	return nil
}
