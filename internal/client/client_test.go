package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Config{BaseURL: srv.URL, Token: "tok", UserAgent: "ua/1"})
	if err != nil {
		t.Fatal(err)
	}
	var waits []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	return c, &waits
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := New(Config{Token: ""}); err == nil {
		t.Fatal("expected an error without token")
	}
	if _, err := New(Config{BaseURL: "ftp://x", Token: "t"}); err == nil {
		t.Fatal("expected an error for a non-http scheme")
	}
	c, err := New(Config{Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL() != DefaultBaseURL {
		t.Fatalf("default base URL = %q", c.BaseURL())
	}
}

func TestPathEscapesSegments(t *testing.T) {
	if got := Path("v1", "uptime", "monitors", "a b/c"); got != "/v1/uptime/monitors/a%20b%2Fc" {
		t.Fatalf("Path = %q", got)
	}
}

func TestRequestHeadersAndBody(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("User-Agent") != "ua/1" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if r.Method != http.MethodPatch || r.URL.Path != "/v1/things/1" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		// Unset Opt omitted, Null sent as null, Value sent.
		if string(body) != `{"name":"x","description":null}` {
			t.Errorf("body = %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1","name":"x"}`))
	})

	type req struct {
		Name        Opt[string] `json:"name,omitzero"`
		Description Opt[string] `json:"description,omitzero"`
		Team        Opt[string] `json:"team,omitzero"`
	}
	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	err := c.Patch(context.Background(), Path("v1", "things", "1"), req{
		Name: Value("x"), Description: Null[string](),
	}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != "1" || out.Name != "x" {
		t.Fatalf("decoded %+v", out)
	}
}

func TestQueryIsEncoded(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "a&b" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[]`))
	})
	var out []any
	if err := c.Get(context.Background(), "/v1/x", url.Values{"name": {"a&b"}}, &out); err != nil {
		t.Fatal(err)
	}
}

func TestErrorDecodingArrayAndString(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   []string
		check  func(error) bool
	}{
		"validation array": {400, `{"statusCode":400,"message":["name must be a string","type is invalid"],"error":"Bad Request"}`, []string{"name must be a string", "type is invalid"}, IsBadRequest},
		"string":           {404, `{"statusCode":404,"message":"Monitor x not found","error":"Not Found"}`, []string{"Monitor x not found"}, IsNotFound},
		"error only":       {409, `{"statusCode":409,"error":"Conflict"}`, []string{"Conflict"}, IsConflict},
		"plan":             {403, `{"statusCode":403,"message":"SMS is a Platform feature.","error":"Forbidden"}`, []string{"SMS is a Platform feature."}, IsForbidden},
		"not json":         {500, `boom`, nil, func(error) bool { return true }},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			c.maxRetries = 0
			err := c.Get(context.Background(), "/v1/x", nil, nil)
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *APIError, got %v", err)
			}
			if apiErr.StatusCode != tc.status {
				t.Fatalf("status = %d", apiErr.StatusCode)
			}
			if strings.Join(apiErr.Messages, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("messages = %q", apiErr.Messages)
			}
			if !tc.check(err) {
				t.Fatalf("status helper did not match %v", err)
			}
			if !strings.Contains(err.Error(), "GET /v1/x") {
				t.Fatalf("error text = %q", err.Error())
			}
		})
	}
}

func TestRetriesRateLimitHonouringRetryAfter(t *testing.T) {
	var calls atomic.Int32
	c, waits := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"statusCode":429,"code":"RATE_LIMITED","message":"slow down","retryAfter":7}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	var out map[string]bool
	// POST is retried on 429: the request was refused before any handler ran.
	if err := c.Post(context.Background(), "/v1/x", map[string]string{}, &out); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || !out["ok"] {
		t.Fatalf("calls = %d, out = %v", calls.Load(), out)
	}
	if len(*waits) != 2 || (*waits)[0] != 7*time.Second {
		t.Fatalf("waits = %v", *waits)
	}
}

func TestRetriesGatewayErrorsOnlyForIdempotentMethods(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	c.maxRetries = 2

	if err := c.Get(context.Background(), "/v1/x", nil, nil); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 3 {
		t.Fatalf("GET calls = %d, want 3", calls.Load())
	}

	calls.Store(0)
	if err := c.Post(context.Background(), "/v1/x", struct{}{}, nil); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 1 {
		t.Fatalf("POST calls = %d, want 1 (never retried on 502)", calls.Load())
	}
}

func TestBackoffIsCapped(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) {})
	if got := c.backoff(0); got != time.Second {
		t.Fatalf("backoff(0) = %v", got)
	}
	if got := c.backoff(20); got != defaultRetryWaitMax {
		t.Fatalf("backoff(20) = %v", got)
	}
}

func TestDeleteNoContent(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s", r.Method)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Delete(context.Background(), "/v1/x/1"); err != nil {
		t.Fatal(err)
	}
}

func TestOptRoundTrip(t *testing.T) {
	type body struct {
		A Opt[string]   `json:"a,omitzero"`
		B Opt[int64]    `json:"b,omitzero"`
		C Opt[[]string] `json:"c,omitzero"`
	}
	raw, err := json.Marshal(body{B: Null[int64](), C: Value([]string{"x"})})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"b":null,"c":["x"]}` {
		t.Fatalf("marshal = %s", raw)
	}
	var back body
	if err := json.Unmarshal([]byte(`{"b":null,"c":["y"]}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.A.IsSet() || !back.B.IsNull() {
		t.Fatalf("decoded presence wrong: %+v", back)
	}
	if v, ok := back.C.Get(); !ok || v[0] != "y" {
		t.Fatalf("decoded value wrong: %+v", back.C)
	}
	if back.B.Ptr() != nil || back.C.Ptr() == nil {
		t.Fatal("Ptr mismatch")
	}
}

func TestParseRetryAfter(t *testing.T) {
	if parseRetryAfter("3") != 3*time.Second {
		t.Fatal("seconds")
	}
	if parseRetryAfter("") != 0 || parseRetryAfter("nope") != 0 {
		t.Fatal("invalid values must be zero")
	}
	future := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	if d := parseRetryAfter(future); d < 80*time.Second || d > 91*time.Second {
		t.Fatalf("http date = %v", d)
	}
}
