package syncer

import (
	"context"
	"errors"
	"sync"
	"time"

	"clipdav/internal/clipboard"
	"clipdav/internal/config"
	"clipdav/internal/crypto"
	"clipdav/internal/protocol"
	"clipdav/internal/webdav"
)

// State represents the sync engine's operational state for tray icons and diagnostics.
type State int

const (
	StateUnconfigured State = iota
	StateConnected
	StateSyncing
	StatePaused
	StateError
)

// StatusInfo summarizes the latest sync status.
type StatusInfo struct {
	State      State
	Message    string
	LastSyncAt time.Time
	LastPreview string
}

// Engine coordinates local clipboard events and WebDAV polling without echo loops.
type Engine struct {
	cb       clipboard.Clipboard
	onStatus func(StatusInfo)

	mu             sync.Mutex
	cfg            config.Config
	client         *webdav.Client
	cipher         *crypto.Cipher
	paused         bool
	configured     bool
	lastETag       string
	lastLocalHash  string
	lastRemoteHash string
	status         StatusInfo
	backoff        time.Duration
	nextAllowed    time.Time
	notifyPollCh   chan struct{}
}

// NewEngine creates a new sync engine.
func NewEngine(cb clipboard.Clipboard, cfg config.Config, onStatus func(StatusInfo)) (*Engine, error) {
	e := &Engine{
		cb:           cb,
		onStatus:     onStatus,
		notifyPollCh: make(chan struct{}, 1),
	}
	if err := e.applyConfig(cfg); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) applyConfig(cfg config.Config) error {
	cfg.Normalize()
	cipher, err := crypto.NewCipher(cfg.SecretKey)
	if err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = cfg
	e.cipher = cipher
	e.lastETag = ""
	e.backoff = 0
	e.nextAllowed = time.Time{}

	if !cfg.IsConfigured() {
		e.configured = false
		e.client = nil
		e.setStatusLocked(StateUnconfigured, "Not configured (edit config.json)")
		return nil
	}

	endpoint, err := cfg.ResolveEndpointURL()
	if err != nil {
		e.configured = false
		e.client = nil
		e.setStatusLocked(StateError, err.Error())
		return nil
	}

	e.configured = true
	e.client = webdav.NewClient(endpoint, cfg.Username, cfg.Password, time.Duration(cfg.TimeoutSec)*time.Second)
	if e.paused {
		e.setStatusLocked(StatePaused, "Sync paused")
	} else {
		e.setStatusLocked(StateConnected, "Ready")
	}
	return nil
}

// Reload updates configuration at runtime.
func (e *Engine) Reload(cfg config.Config) error {
	if err := e.applyConfig(cfg); err != nil {
		return err
	}
	select {
	case e.notifyPollCh <- struct{}{}:
	default:
	}
	return nil
}

// SetPaused toggles sync pause state.
func (e *Engine) SetPaused(paused bool) {
	e.mu.Lock()
	e.paused = paused
	if !e.configured {
		e.setStatusLocked(StateUnconfigured, "Not configured (edit config.json)")
	} else if paused {
		e.setStatusLocked(StatePaused, "Sync paused")
	} else {
		e.setStatusLocked(StateConnected, "Ready")
	}
	e.mu.Unlock()

	if !paused {
		select {
		case e.notifyPollCh <- struct{}{}:
		default:
		}
	}
}

// IsPaused reports whether sync is paused.
func (e *Engine) IsPaused() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.paused
}

// Status returns a snapshot of the current sync status.
func (e *Engine) Status() StatusInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (e *Engine) setStatusLocked(state State, msg string) {
	e.status.State = state
	e.status.Message = msg
	snapshot := e.status
	cb := e.onStatus
	if cb != nil {
		go cb(snapshot)
	}
}

// Start runs local clipboard watching and remote WebDAV polling until ctx is canceled.
func (e *Engine) Start(ctx context.Context) error {
	// Seed lastLocalHash with current clipboard without blindly overwriting remote on startup.
	if initial, err := e.cb.ReadText(); err == nil && initial != "" {
		e.mu.Lock()
		e.lastLocalHash = crypto.SHA256Hex(initial)
		e.mu.Unlock()
	}

	// Initial pull at startup.
	_ = e.PullOnce(ctx)

	localEvents := make(chan struct{}, 16)
	watchErrCh := make(chan error, 1)
	go func() {
		watchErrCh <- e.cb.Watch(ctx, func() {
			select {
			case localEvents <- struct{}{}:
			default:
			}
		})
	}()

	debounce := time.NewTimer(time.Hour)
	if !debounce.Stop() {
		select {
		case <-debounce.C:
		default:
		}
	}
	pendingUpload := false

	for {
		pollInterval := e.currentPollInterval()
		pollTimer := time.NewTimer(pollInterval)

		select {
		case <-ctx.Done():
			pollTimer.Stop()
			debounce.Stop()
			return nil
		case err := <-watchErrCh:
			pollTimer.Stop()
			if err != nil && ctx.Err() == nil {
				e.mu.Lock()
				e.setStatusLocked(StateError, "Clipboard watch error: "+err.Error())
				e.mu.Unlock()
			}
			// Keep polling remote even if watch exited unexpectedly.
			watchErrCh = nil
		case <-localEvents:
			pollTimer.Stop()
			if !pendingUpload {
				pendingUpload = true
			}
			if !debounce.Stop() {
				select {
				case <-debounce.C:
				default:
				}
			}
			debounce.Reset(150 * time.Millisecond)
		case <-debounce.C:
			pollTimer.Stop()
			if pendingUpload {
				pendingUpload = false
				_ = e.PushLocalIfChanged(ctx)
			}
		case <-pollTimer.C:
			_ = e.PullOnce(ctx)
		case <-e.notifyPollCh:
			pollTimer.Stop()
			_ = e.PullOnce(ctx)
		}
	}
}

func (e *Engine) currentPollInterval() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	base := time.Duration(e.cfg.PollIntervalSec) * time.Second
	if base < time.Second {
		base = time.Second
	}
	if !e.nextAllowed.IsZero() {
		if wait := time.Until(e.nextAllowed); wait > base {
			return wait
		}
	}
	return base
}

// SyncNow triggers an immediate pull, and if local clipboard is newer/unsent, pushes it.
func (e *Engine) SyncNow(ctx context.Context) error {
	if err := e.PushLocalIfChanged(ctx); err != nil {
		return err
	}
	return e.PullOnce(ctx)
}

// PushLocalIfChanged reads the local clipboard and uploads it if changed and not an echo.
func (e *Engine) PushLocalIfChanged(ctx context.Context) error {
	e.mu.Lock()
	if !e.configured || e.paused || e.client == nil {
		e.mu.Unlock()
		return nil
	}
	if !e.nextAllowed.IsZero() && time.Now().Before(e.nextAllowed) {
		e.mu.Unlock()
		return nil
	}
	cfg := e.cfg
	cipher := e.cipher
	client := e.client
	e.mu.Unlock()

	text, err := e.cb.ReadText()
	if err != nil {
		return err
	}
	if text == "" || len(text) > cfg.MaxBytes {
		return nil
	}
	hash := crypto.SHA256Hex(text)

	e.mu.Lock()
	if hash == e.lastRemoteHash || hash == e.lastLocalHash {
		e.mu.Unlock()
		return nil
	}
	e.setStatusLocked(StateSyncing, "Uploading clipboard...")
	e.mu.Unlock()

	raw, _, err := protocol.EncodeText(cfg.DeviceID, text, cipher)
	if err != nil {
		e.recordError(err)
		return err
	}
	etag, err := client.Push(ctx, raw)
	if err != nil {
		e.recordError(err)
		return err
	}

	e.mu.Lock()
	e.lastLocalHash = hash
	if etag != "" {
		e.lastETag = etag
	}
	e.backoff = 0
	e.nextAllowed = time.Time{}
	e.status.LastSyncAt = time.Now()
	e.status.LastPreview = previewText(text)
	e.setStatusLocked(StateConnected, "Synced (uploaded)")
	e.mu.Unlock()
	return nil
}

// PullOnce checks WebDAV for newer remote clipboard text and applies it locally.
func (e *Engine) PullOnce(ctx context.Context) error {
	e.mu.Lock()
	if !e.configured || e.paused || e.client == nil {
		e.mu.Unlock()
		return nil
	}
	if !e.nextAllowed.IsZero() && time.Now().Before(e.nextAllowed) {
		e.mu.Unlock()
		return nil
	}
	cfg := e.cfg
	cipher := e.cipher
	client := e.client
	etag := e.lastETag
	e.mu.Unlock()

	raw, newETag, notModified, notFound, err := client.Pull(ctx, etag)
	if err != nil {
		e.recordError(err)
		return err
	}

	e.mu.Lock()
	e.backoff = 0
	e.nextAllowed = time.Time{}
	e.mu.Unlock()

	if notModified || notFound {
		e.mu.Lock()
		if e.status.State == StateError || e.status.State == StateSyncing {
			e.setStatusLocked(StateConnected, "Ready")
		}
		e.mu.Unlock()
		return nil
	}

	text, payload, err := protocol.DecodeText(raw, cipher)
	if err != nil {
		e.recordError(err)
		return err
	}

	e.mu.Lock()
	if newETag != "" {
		e.lastETag = newETag
	}
	// Ignore our own device's upload or content already applied locally.
	if payload.DeviceID == cfg.DeviceID || payload.Hash == e.lastLocalHash || payload.Hash == e.lastRemoteHash {
		if e.status.State != StateConnected {
			e.setStatusLocked(StateConnected, "Ready")
		}
		e.mu.Unlock()
		return nil
	}
	if text == "" || len(text) > cfg.MaxBytes {
		e.mu.Unlock()
		return nil
	}

	// Set echo-prevention hashes BEFORE writing local clipboard so watcher ignores it.
	e.lastRemoteHash = payload.Hash
	e.lastLocalHash = payload.Hash
	e.setStatusLocked(StateSyncing, "Applying remote clipboard...")
	e.mu.Unlock()

	if err := e.cb.WriteText(text); err != nil {
		e.recordError(err)
		return err
	}

	e.mu.Lock()
	e.status.LastSyncAt = time.Now()
	e.status.LastPreview = previewText(text)
	e.setStatusLocked(StateConnected, "Synced (received)")
	e.mu.Unlock()
	return nil
}

func (e *Engine) recordError(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var rlErr *webdav.RateLimitError
	if errors.As(err, &rlErr) {
		wait := rlErr.RetryAfter
		if wait <= 0 {
			wait = 30 * time.Second
		}
		if wait > 60*time.Second {
			wait = 60 * time.Second
		}
		e.backoff = wait
		e.nextAllowed = time.Now().Add(wait)
		e.setStatusLocked(StateError, err.Error())
		return
	}

	if e.backoff == 0 {
		e.backoff = 5 * time.Second
	} else {
		e.backoff *= 2
		if e.backoff > 60*time.Second {
			e.backoff = 60 * time.Second
		}
	}
	e.nextAllowed = time.Now().Add(e.backoff)
	e.setStatusLocked(StateError, err.Error())
}

func previewText(s string) string {
	r := []rune(s)
	if len(r) > 36 {
		return string(r[:36]) + "..."
	}
	return s
}
