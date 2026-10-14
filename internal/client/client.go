// Package client is a small, dependency-free HTTP client for the Mihari
// configuration API (`/v1/...` on https://platform.mihari.io).
//
// It owns transport concerns only — authentication, JSON encoding, error
// decoding and retries. The typed calls for each API area live next to the
// Terraform resources that use them (internal/services/<area>/api.go).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// DefaultBaseURL is the production platform.
const DefaultBaseURL = "https://platform.mihari.io"

const (
	defaultTimeout      = 60 * time.Second
	defaultMaxRetries   = 5
	defaultRetryWaitMin = 1 * time.Second
	defaultRetryWaitMax = 30 * time.Second
	maxErrorBodyBytes   = 64 << 10
)

// Config configures a Client. Only BaseURL and Token are required.
type Config struct {
	BaseURL    string
	Token      string
	UserAgent  string
	HTTPClient *http.Client
	// MaxRetries bounds retries of rate-limited (429) and transient (502, 503,
	// 504, network) failures. Zero means the default (5); negative disables.
	MaxRetries int
	// RetryWaitMin / RetryWaitMax bound the exponential backoff used when the
	// server does not say how long to wait. Zero means the defaults.
	RetryWaitMin time.Duration
	RetryWaitMax time.Duration
}

// Client calls the Mihari API with an organization API token.
type Client struct {
	baseURL      *url.URL
	token        string
	userAgent    string
	http         *http.Client
	maxRetries   int
	retryWaitMin time.Duration
	retryWaitMax time.Duration
	sleep        func(context.Context, time.Duration) error
}

// New validates cfg and returns a ready Client.
func New(cfg Config) (*Client, error) {
	raw := strings.TrimSpace(cfg.BaseURL)
	if raw == "" {
		raw = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid API URL %q: %w", raw, err)
	}
	if base.Scheme != "https" && base.Scheme != "http" {
		return nil, fmt.Errorf("invalid API URL %q: scheme must be http or https", raw)
	}
	if base.Host == "" {
		return nil, fmt.Errorf("invalid API URL %q: missing host", raw)
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("an API token is required")
	}

	c := &Client{
		baseURL:      base,
		token:        strings.TrimSpace(cfg.Token),
		userAgent:    cfg.UserAgent,
		http:         cfg.HTTPClient,
		maxRetries:   cfg.MaxRetries,
		retryWaitMin: cfg.RetryWaitMin,
		retryWaitMax: cfg.RetryWaitMax,
		sleep:        sleepContext,
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: defaultTimeout}
	}
	if c.userAgent == "" {
		c.userAgent = "terraform-provider-mihari"
	}
	switch {
	case c.maxRetries == 0:
		c.maxRetries = defaultMaxRetries
	case c.maxRetries < 0:
		c.maxRetries = 0
	}
	if c.retryWaitMin <= 0 {
		c.retryWaitMin = defaultRetryWaitMin
	}
	if c.retryWaitMax <= 0 {
		c.retryWaitMax = defaultRetryWaitMax
	}
	return c, nil
}

// BaseURL returns the API root this client talks to.
func (c *Client) BaseURL() string { return c.baseURL.String() }

// Path joins escaped path segments into an absolute API path:
// Path("v1", "uptime", "monitors", id) == "/v1/uptime/monitors/<id>".
func Path(segments ...string) string {
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(strings.Trim(s, "/")))
	}
	return b.String()
}

// Get decodes the JSON response of GET path?query into out (if non-nil).
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	return c.Do(ctx, http.MethodGet, path, query, nil, out)
}

// Post sends body as JSON and decodes the response into out (if non-nil).
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPost, path, nil, body, out)
}

// Patch sends body as JSON and decodes the response into out (if non-nil).
func (c *Client) Patch(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPatch, path, nil, body, out)
}

// Delete issues DELETE path. A 404 is returned as an *APIError; callers that
// treat "already gone" as success use IsNotFound.
func (c *Client) Delete(ctx context.Context, path string) error {
	return c.Do(ctx, http.MethodDelete, path, nil, nil, nil)
}

// Do performs one API call with retries. A non-2xx answer is an *APIError.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encoding %s %s request: %w", method, path, err)
		}
	}

	target := c.baseURL.JoinPath(path)
	if len(query) > 0 {
		target.RawQuery = query.Encode()
	}

	for attempt := 0; ; attempt++ {
		resp, err := c.send(ctx, method, target.String(), payload)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// A transport error on a non-idempotent call may hide a request the
			// server already applied: retrying a POST could create a duplicate.
			if method == http.MethodPost || attempt >= c.maxRetries {
				return fmt.Errorf("%s %s: %w", method, path, err)
			}
			if werr := c.sleep(ctx, c.backoff(attempt)); werr != nil {
				return werr
			}
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return decodeBody(resp, method, path, out)
		}

		apiErr := newAPIError(resp, method, path)
		if attempt < c.maxRetries && c.retryable(method, resp.StatusCode) {
			wait := apiErr.RetryAfter
			if wait <= 0 {
				wait = c.backoff(attempt)
			}
			if wait > c.retryWaitMax {
				wait = c.retryWaitMax
			}
			tflog.Debug(ctx, "Mihari API call will be retried", map[string]any{
				"method": method, "path": path, "status": resp.StatusCode,
				"attempt": attempt + 1, "wait": wait.String(),
			})
			if werr := c.sleep(ctx, wait); werr != nil {
				return werr
			}
			continue
		}
		return apiErr
	}
}

func (c *Client) send(ctx context.Context, method, target string, payload []byte) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	started := time.Now()
	resp, err := c.http.Do(req)
	fields := map[string]any{"method": method, "url": target, "duration": time.Since(started).String()}
	if err != nil {
		fields["error"] = err.Error()
		tflog.Debug(ctx, "Mihari API request failed", fields)
		return nil, err
	}
	fields["status"] = resp.StatusCode
	tflog.Debug(ctx, "Mihari API request", fields)
	return resp, nil
}

// retryable: 429 is always safe to retry (the request was refused before any
// handler ran). Gateway errors are retried only for idempotent methods.
func (c *Client) retryable(method string, status int) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	if method == http.MethodPost {
		return false
	}
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (c *Client) backoff(attempt int) time.Duration {
	wait := time.Duration(float64(c.retryWaitMin) * math.Pow(2, float64(attempt)))
	if wait > c.retryWaitMax || wait <= 0 {
		return c.retryWaitMax
	}
	return wait
}

func decodeBody(resp *http.Response, method, path string, out any) error {
	defer func() { _ = resp.Body.Close() }()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding %s %s response: %w", method, path, err)
	}
	return nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// parseRetryAfter accepts delta-seconds or an HTTP date.
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
