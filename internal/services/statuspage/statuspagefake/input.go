package statuspagefake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	maxName = 255
	maxInt4 = 2147483647
)

// fields is a decoded JSON object body: it keeps the difference between an
// absent key (PATCH: unchanged) and an explicit null (clear / 400).
type fields map[string]json.RawMessage

// errs collects ValidationPipe-style messages (answered as one 400).
type errs []string

func (e *errs) add(format string, args ...any) { *e = append(*e, fmt.Sprintf(format, args...)) }

func decode(w http.ResponseWriter, r *http.Request) (fields, bool) {
	var in fields
	if !acctest.ReadJSON(w, r, &in) {
		return nil, false
	}
	if in == nil {
		acctest.WriteError(w, http.StatusBadRequest, "request body must be a JSON object")
		return nil, false
	}
	return in, true
}

func (f fields) present(key string) bool {
	_, ok := f[key]
	return ok
}

func (f fields) isNull(key string) bool {
	raw, ok := f[key]
	return ok && bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// str decodes a string field. present is false when the key is absent; val
// is nil for an explicit null (an error unless nullable).
func (f fields) str(key string, nullable bool, e *errs) (val *string, present bool) {
	raw, ok := f[key]
	if !ok {
		return nil, false
	}
	if f.isNull(key) {
		if !nullable {
			e.add("%s must not be null", key)
		}
		return nil, true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		e.add("%s must be a string", key)
		return nil, true
	}
	return &s, true
}

// nullableText decodes a nullable text field, normalising "" to null.
func (f fields) nullableText(key string, e *errs) (val *string, present bool) {
	v, ok := f.str(key, true, e)
	if v != nil && *v == "" {
		return nil, ok
	}
	return v, ok
}

func (f fields) boolean(key string, e *errs) (val bool, present bool) {
	raw, ok := f[key]
	if !ok {
		return false, false
	}
	if f.isNull(key) {
		e.add("%s must not be null", key)
		return false, true
	}
	if err := json.Unmarshal(raw, &val); err != nil {
		e.add("%s must be a boolean value", key)
	}
	return val, true
}

func (f fields) integer(key string, lowest int, e *errs) (val int, present bool) {
	raw, ok := f[key]
	if !ok {
		return 0, false
	}
	if f.isNull(key) {
		e.add("%s must not be null", key)
		return 0, true
	}
	if err := json.Unmarshal(raw, &val); err != nil {
		e.add("%s must be an integer number", key)
		return 0, true
	}
	if val < lowest {
		e.add("%s must not be less than %d", key, lowest)
	}
	if val > maxInt4 {
		e.add("%s must not be greater than %d", key, maxInt4)
	}
	return val, true
}

func (f fields) strings(key string, e *errs) (val []string, present bool) {
	raw, ok := f[key]
	if !ok {
		return nil, false
	}
	if f.isNull(key) {
		e.add("%s must be an array", key)
		return nil, true
	}
	if err := json.Unmarshal(raw, &val); err != nil {
		e.add("%s must be an array of strings", key)
		return nil, true
	}
	if val == nil {
		val = []string{}
	}
	return val, true
}

func (f fields) object(key string, e *errs) (val fields, present bool) {
	raw, ok := f[key]
	if !ok {
		return nil, false
	}
	if f.isNull(key) {
		return nil, true
	}
	if err := json.Unmarshal(raw, &val); err != nil || val == nil {
		e.add("%s must be an object", key)
		return nil, true
	}
	return val, true
}

func oneOf[T comparable](v T, allowed ...T) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// name decodes a required-when-present, trimmed name/title (the API trims
// before validating 1..255 characters).
func (f fields) name(key string, e *errs) (val *string, present bool) {
	v, ok := f.str(key, false, e)
	if v == nil {
		return nil, ok
	}
	trimmed := strings.TrimSpace(*v)
	lengthBetween(e, key, trimmed, 1, maxName)
	return &trimmed, ok
}

func lengthBetween(e *errs, key, v string, lowest, highest int) {
	if n := len([]rune(v)); n < lowest || n > highest {
		e.add("%s must be between %d and %d characters", key, lowest, highest)
	}
}

func strPtr(s string) *string { return &s }
