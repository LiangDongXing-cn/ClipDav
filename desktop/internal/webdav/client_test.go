package webdav

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestPullPushAndCaching(t *testing.T) {
	var (
		mu      sync.Mutex
		stored  []byte
		etag    string
		force429 bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "u" || pass != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if force429 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}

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
			etag = `"etag-1"`
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/clipdav-latest.json", "u", "p", 3*time.Second)
	ctx := context.Background()

	// 1. 404 initially
	_, _, _, notFound, err := c.Pull(ctx, "")
	if err != nil || !notFound {
		t.Fatalf("expected notFound=true, err=nil; got notFound=%v err=%v", notFound, err)
	}

	// 2. Push
	newTag, err := c.Push(ctx, []byte(`{"hello":"world"}`))
	if err != nil || newTag != `"etag-1"` {
		t.Fatalf("Push got tag=%q err=%v", newTag, err)
	}

	// 3. Pull with old empty ETag -> 200
	body, gotTag, notMod, notFound, err := c.Pull(ctx, "")
	if err != nil || notMod || notFound || gotTag != `"etag-1"` || string(body) != `{"hello":"world"}` {
		t.Fatalf("Pull 200 unexpected: body=%q tag=%q notMod=%v notFound=%v err=%v", body, gotTag, notMod, notFound, err)
	}

	// 4. Pull with matching ETag -> 304
	_, _, notMod, _, err = c.Pull(ctx, gotTag)
	if err != nil || !notMod {
		t.Fatalf("expected 304 notModified=true, got notMod=%v err=%v", notMod, err)
	}

	// 5. 429 rate limit
	mu.Lock()
	force429 = true
	mu.Unlock()
	_, _, _, _, err = c.Pull(ctx, "")
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) || rlErr.RetryAfter != 7*time.Second {
		t.Fatalf("expected RateLimitError(7s), got %v", err)
	}

	// 6. Auth error
	bad := NewClient(srv.URL+"/clipdav-latest.json", "u", "wrong", 3*time.Second)
	_, _, _, _, err = bad.Pull(ctx, "")
	if !IsAuthError(err) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestAutoCreateNestedDirectoryOnPushAndTestConnection(t *testing.T) {
	var (
		mu      sync.Mutex
		dirs    = map[string]bool{"/dav/": true}
		stored  []byte
		mkcols  []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			mkcols = append(mkcols, r.URL.Path)
			if r.URL.Path == "/dav/" {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			// Require parent to exist
			if r.URL.Path == "/dav/Tools/" {
				dirs["/dav/Tools/"] = true
				w.WriteHeader(http.StatusCreated)
				return
			}
			if r.URL.Path == "/dav/Tools/ClipDav/" {
				if !dirs["/dav/Tools/"] {
					w.WriteHeader(http.StatusConflict)
					return
				}
				dirs["/dav/Tools/ClipDav/"] = true
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodGet:
			if stored == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(stored)
		case http.MethodPut:
			if !dirs["/dav/Tools/ClipDav/"] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			b, _ := io.ReadAll(r.Body)
			stored = b
			w.Header().Set("ETag", `"etag-nested"`)
			w.WriteHeader(http.StatusCreated)
		case http.MethodOptions:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/dav/Tools/ClipDav/clipdav-latest.json", "u", "p", 3*time.Second)
	ctx := context.Background()

	// Push before folder exists should auto-MKCOL and succeed.
	tag, err := c.Push(ctx, []byte(`{"ok":true}`))
	if err != nil || tag != `"etag-nested"` {
		t.Fatalf("expected auto-MKCOL Push to succeed, got tag=%q err=%v", tag, err)
	}
	if !dirs["/dav/Tools/"] || !dirs["/dav/Tools/ClipDav/"] {
		t.Fatalf("expected nested directories to be created, got dirs=%v mkcols=%v", dirs, mkcols)
	}

	// TestConnection on a fresh missing path should also auto-create folders.
	mu.Lock()
	dirs = map[string]bool{"/dav/": true}
	stored = nil
	mu.Unlock()
	if err := c.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}
	if !dirs["/dav/Tools/ClipDav/"] {
		t.Fatalf("expected TestConnection to auto-create nested folder")
	}
}
