package webdav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RateLimitError indicates the WebDAV server returned HTTP 429.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("webdav rate limited (429), retry after %s", e.RetryAfter)
	}
	return "webdav rate limited (429)"
}

// HTTPError represents an unexpected non-2xx HTTP response.
type HTTPError struct {
	StatusCode int
	Body       string
}

func (e *HTTPError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("webdav HTTP %d: %s", e.StatusCode, e.Body)
	}
	return fmt.Sprintf("webdav HTTP %d", e.StatusCode)
}

// Client talks to a single WebDAV endpoint using HTTP Basic Auth and ETag caching.
type Client struct {
	endpoint   string
	username   string
	password   string
	httpClient *http.Client
}

// NewClient constructs a WebDAV client for endpoint.
func NewClient(endpoint, username, password string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		endpoint: endpoint,
		username: username,
		password: password,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// Pull fetches the latest payload if changed since lastETag.
func (c *Client) Pull(ctx context.Context, lastETag string) (body []byte, newETag string, notModified bool, notFound bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return nil, "", false, false, err
	}
	c.applyAuth(req)
	if lastETag != "" {
		req.Header.Set("If-None-Match", lastETag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", false, false, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, lastETag, true, false, nil
	case http.StatusNotFound:
		return nil, "", false, true, nil
	case http.StatusTooManyRequests:
		return nil, "", false, false, &RateLimitError{RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	case http.StatusOK:
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if readErr != nil {
			return nil, "", false, false, readErr
		}
		return data, resp.Header.Get("ETag"), false, false, nil
	default:
		return nil, "", false, false, readHTTPError(resp)
	}
}

// Push uploads raw JSON payload via PUT and returns any ETag header from the server.
func (c *Client) Push(ctx context.Context, body []byte) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	c.applyAuth(req)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return resp.Header.Get("ETag"), nil
	case http.StatusTooManyRequests:
		return "", &RateLimitError{RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	default:
		return "", readHTTPError(resp)
	}
}

// TestConnection verifies reachability and credentials against the endpoint.
func (c *Client) TestConnection(ctx context.Context) error {
	_, _, _, notFound, err := c.Pull(ctx, "")
	if err != nil {
		return err
	}
	if notFound {
		// Try OPTIONS on parent directory to verify auth even before first upload.
		parent := parentURL(c.endpoint)
		req, err := http.NewRequestWithContext(ctx, http.MethodOptions, parent, nil)
		if err != nil {
			return err
		}
		c.applyAuth(req)
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return readHTTPError(resp)
		}
	}
	return nil
}

func (c *Client) applyAuth(req *http.Request) {
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	req.Header.Set("User-Agent", "ClipDav/1.0")
}

func parentURL(raw string) string {
	idx := strings.LastIndex(raw, "/")
	if idx <= len("https://") {
		return raw
	}
	return raw[:idx+1]
}

func readHTTPError(resp *http.Response) error {
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return &HTTPError{
		StatusCode: resp.StatusCode,
		Body:       strings.TrimSpace(string(snippet)),
	}
}

func parseRetryAfter(val string) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 0
}

// IsAuthError checks if err is an HTTP 401 or 403 error.
func IsAuthError(err error) bool {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusUnauthorized || httpErr.StatusCode == http.StatusForbidden
	}
	return false
}
