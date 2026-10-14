package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// APIError is a non-2xx answer from the Mihari API.
//
// The platform answers NestJS error bodies:
//
//	{"statusCode":400,"message":["name must be a string"],"error":"Bad Request"}
//	{"statusCode":403,"message":"… is a Platform feature …","error":"Forbidden"}
//	{"statusCode":429,"code":"RATE_LIMITED","message":"…","retryAfter":12}
//
// `message` is a string OR an array of strings; both land in Messages.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	// Messages are the human-readable reasons, in server order.
	Messages []string
	// Code is the machine-readable code when the server sends one (e.g. RATE_LIMITED).
	Code string
	// RetryAfter is how long the server asked to wait (429), zero if unknown.
	RetryAfter time.Duration
	// Body is the raw (truncated) response body, for debugging.
	Body string
}

func (e *APIError) Error() string {
	reason := strings.Join(e.Messages, "; ")
	if reason == "" {
		reason = strings.TrimSpace(e.Body)
	}
	if reason == "" {
		reason = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.StatusCode, reason)
}

// IsNotFound reports whether err is a 404 from the API.
func IsNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

// IsConflict reports whether err is a 409 from the API.
func IsConflict(err error) bool { return hasStatus(err, http.StatusConflict) }

// IsForbidden reports whether err is a 403 (plan limit or Platform-only feature).
func IsForbidden(err error) bool { return hasStatus(err, http.StatusForbidden) }

// IsBadRequest reports whether err is a 400 (validation).
func IsBadRequest(err error) bool { return hasStatus(err, http.StatusBadRequest) }

func hasStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

type errorBody struct {
	Message    json.RawMessage `json:"message"`
	Error      string          `json:"error"`
	Code       string          `json:"code"`
	RetryAfter *float64        `json:"retryAfter"`
}

func newAPIError(resp *http.Response, method, path string) *APIError {
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))

	apiErr := &APIError{
		StatusCode: resp.StatusCode,
		Method:     method,
		Path:       path,
		Body:       string(raw),
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
	}

	var body errorBody
	if json.Unmarshal(raw, &body) != nil {
		return apiErr
	}
	apiErr.Code = body.Code
	apiErr.Messages = decodeMessages(body.Message)
	if len(apiErr.Messages) == 0 && body.Error != "" {
		apiErr.Messages = []string{body.Error}
	}
	if apiErr.RetryAfter == 0 && body.RetryAfter != nil && *body.RetryAfter > 0 {
		apiErr.RetryAfter = time.Duration(*body.RetryAfter * float64(time.Second))
	}
	return apiErr
}

func decodeMessages(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		if one == "" {
			return nil
		}
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return []string{string(raw)}
}
