package syncer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"clipdav/internal/config"
	"clipdav/internal/crypto"
	"clipdav/internal/protocol"
)

type mockClipboard struct {
	mu       sync.Mutex
	text     string
	writes   int
	onChange func()
}

func (m *mockClipboard) ReadText() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.text, nil
}

func (m *mockClipboard) WriteText(text string) error {
	m.mu.Lock()
	m.text = text
	m.writes++
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb()
	}
	return nil
}

func (m *mockClipboard) Watch(ctx context.Context, onChange func()) error {
	m.mu.Lock()
	m.onChange = onChange
	m.mu.Unlock()
	<-ctx.Done()
	return nil
}

func (m *mockClipboard) SetFromUser(text string) {
	_ = m.WriteText(text)
}

func newTestDAVServer() (*httptest.Server, *int) {
	var (
		mu       sync.Mutex
		stored   []byte
		etag     string
		putCount int
		seq      int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if stored == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(stored)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			stored = b
			putCount++
			seq++
			etag = `"` + string(rune('a'+seq)) + `"`
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusCreated)
		}
	}))
	return srv, &putCount
}

func TestEchoLoopAndSync(t *testing.T) {
	srv, putCount := newTestDAVServer()
	defer srv.Close()

	// Seed remote with encrypted message from android-1
	c, _ := crypto.NewCipher("shared-pass")
	seedRaw, _, _ := protocol.EncodeText("android-1", "from phone", c)
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/clipdav-latest.json", strings.NewReader(string(seedRaw)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	cb := &mockClipboard{}
	cfg := config.Config{
		WebDAVURL:       srv.URL,
		Username:        "u",
		Password:        "p",
		SecretKey:       "shared-pass",
		DeviceID:        "win-1",
		PollIntervalSec: 1,
		MaxBytes:        100,
		TimeoutSec:      3,
	}

	eng, err := NewEngine(cb, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Pull remote -> writes to local clipboard without re-uploading!
	if err := eng.PullOnce(context.Background()); err != nil {
		t.Fatalf("PullOnce failed: %v", err)
	}
	got, _ := cb.ReadText()
	if got != "from phone" {
		t.Fatalf("expected clipboard 'from phone', got %q", got)
	}
	beforePush := *putCount
	if err := eng.PushLocalIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *putCount != beforePush {
		t.Fatalf("echo loop detected: PUT count increased from %d to %d", beforePush, *putCount)
	}

	// User copies new text -> uploads once
	cb.SetFromUser("from pc")
	if err := eng.PushLocalIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *putCount != beforePush+1 {
		t.Fatalf("expected 1 upload, got %d", *putCount-beforePush)
	}

	// Pulling own upload must NOT rewrite clipboard
	writesBefore := cb.writes
	if err := eng.PullOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if cb.writes != writesBefore {
		t.Fatalf("self upload caused redundant clipboard write")
	}

	// Oversize guard
	cb.SetFromUser(strings.Repeat("x", 101))
	if err := eng.PushLocalIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *putCount != beforePush+1 {
		t.Fatalf("oversize clipboard should not be uploaded")
	}

	// Pause guard
	eng.SetPaused(true)
	cb.SetFromUser("while paused")
	if err := eng.PushLocalIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *putCount != beforePush+1 {
		t.Fatalf("paused engine should not upload")
	}

	// Start/stop loop sanity check
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("Start exited with error: %v", err)
	}
}
