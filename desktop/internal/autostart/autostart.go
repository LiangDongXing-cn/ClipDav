package autostart

// Manager manages OS login autostart registration for ClipDav.
type Manager interface {
	IsEnabled() (bool, error)
	Enable() error
	Disable() error
}
