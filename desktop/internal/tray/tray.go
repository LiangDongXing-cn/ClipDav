package tray

import (
	"context"

	"clipdav/internal/syncer"
)

// Callbacks connects system tray menu actions to the application controller.
type Callbacks struct {
	OnOpenSettings    func()
	OnSyncNow         func()
	OnTogglePause     func() bool
	IsPaused          func() bool
	OnToggleAutostart func() (bool, error)
	IsAutostart       func() bool
	OnOpenConfig      func()
	OnReloadConfig    func()
	OnQuit            func()
}

// Tray controls the OS notification area icon and menu.
type Tray interface {
	Run(ctx context.Context) error
	UpdateState(state syncer.State, statusLine string)
}
