package client

import (
	"bytes"
	"encoding/json"
)

// Opt is a tri-state request field for the API's PATCH semantics:
//
//   - zero value (unset): the key is OMITTED from the JSON body — "unchanged"
//     on PATCH, "server default" on create. Requires the `omitzero` tag:
//     `json:"name,omitzero"`.
//   - Null[T](): the key is sent as JSON null — "clear this nullable field".
//   - Value(v): the key is sent with v.
//
// Opt also decodes: a key present in the JSON sets it (null included), an
// absent key leaves it unset — which is what the test fakes need to apply the
// same PATCH semantics as the platform.
type Opt[T any] struct {
	set  bool
	null bool
	v    T
}

// Value returns a set, non-null Opt.
func Value[T any](v T) Opt[T] { return Opt[T]{set: true, v: v} }

// Null returns an Opt that encodes as JSON null.
func Null[T any]() Opt[T] { return Opt[T]{set: true, null: true} }

// IsZero reports whether the Opt is unset (used by `omitzero`).
func (o Opt[T]) IsZero() bool { return !o.set }

// IsSet reports whether the key is present (null or value).
func (o Opt[T]) IsSet() bool { return o.set }

// IsNull reports whether the Opt is an explicit null.
func (o Opt[T]) IsNull() bool { return o.set && o.null }

// Get returns the value and whether a non-null value is present.
func (o Opt[T]) Get() (T, bool) { return o.v, o.set && !o.null }

// Ptr returns a pointer to the value, or nil when unset or null.
func (o Opt[T]) Ptr() *T {
	if !o.set || o.null {
		return nil
	}
	v := o.v
	return &v
}

// MarshalJSON implements json.Marshaler.
func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if !o.set || o.null {
		return []byte("null"), nil
	}
	return json.Marshal(o.v)
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.null = true
		var zero T
		o.v = zero
		return nil
	}
	o.null = false
	return json.Unmarshal(b, &o.v)
}
