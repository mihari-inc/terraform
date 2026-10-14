package acctest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// FakeAPI is an in-process mirror of the Mihari `/v1` configuration API.
//
// It is a CONTRACT MIRROR, not a stub: each domain registers handlers that
// apply the same defaults, normalizations, validations (400), lookups (404)
// and conflicts (409) as the platform, so a provider bug that the real API
// would expose (an "inconsistent result after apply", a lost field) shows up
// in the fake too.
//
// All handlers run under one mutex: requests are serialized, so handlers can
// read and write the shared state without further locking.
type FakeAPI struct {
	URL   string
	Token string

	t   testing.TB
	srv *httptest.Server
	mux *http.ServeMux

	mu        sync.Mutex
	seq       int
	idPrefix  string
	clock     time.Time
	state     map[string]any
	lookups   map[string]func(id string) (string, bool)
	referrers []func(kind, id string) []string

	// Members and Regions are the seeded organization (see fake_org.go).
	Members []FakeMember
	Regions []FakeRegion
	// Requests records every authenticated call ("METHOD /path"), in order.
	Requests []string
}

// NewFakeAPI starts a fake with the organization routes plus the given
// domain registrations, and stops it when the test ends.
func NewFakeAPI(t testing.TB, register ...func(*FakeAPI)) *FakeAPI {
	t.Helper()
	f := &FakeAPI{
		Token:    "mih_live_faketoken",
		t:        t,
		mux:      http.NewServeMux(),
		idPrefix: "00000000",
		clock:    time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC),
		state:    map[string]any{},
		lookups:  map[string]func(string) (string, bool){},
	}
	f.seedOrganization()
	registerOrganization(f)
	for _, r := range register {
		r(f)
	}
	f.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotFound, fmt.Sprintf("Cannot %s %s", r.Method, r.URL.Path))
	})
	f.srv = httptest.NewServer(f.mux)
	f.URL = f.srv.URL
	t.Cleanup(f.srv.Close)
	return f
}

// Handle registers an authenticated handler for a Go 1.22 mux pattern such as
// "GET /v1/uptime/monitors/{id}". The handler runs under the fake's lock.
func (f *FakeAPI) Handle(pattern string, h http.HandlerFunc) {
	f.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+f.Token {
			WriteError(w, http.StatusUnauthorized, "Invalid API token")
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.Requests = append(f.Requests, r.Method+" "+r.URL.Path)
		h(w, r)
	})
}

// Do runs fn under the fake's lock — for tests that inspect or mutate the
// fake's state directly (e.g. simulate a change made in the web UI).
func (f *FakeAPI) Do(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// NewID returns a fresh, deterministic UUID (v4 layout).
func (f *FakeAPI) NewID() string {
	f.seq++
	return fmt.Sprintf("%s-0000-4000-8000-%012d", f.idPrefix, f.seq)
}

// UseLetterIDs makes NewID start the IDs it returns with hex letters
// ("abcdef00-…") instead of digits only, for tests where the case of an ID
// matters: the API accepts UUIDs in any case and answers them in lower case.
// Call it through Do, before the objects are created.
func (f *FakeAPI) UseLetterIDs() {
	f.idPrefix = "abcdef00"
}

// Now returns a strictly increasing timestamp in the API's format
// (`Date#toJSON`: millisecond precision, Z).
func (f *FakeAPI) Now() string {
	f.clock = f.clock.Add(time.Second)
	return f.clock.Format("2006-01-02T15:04:05.000Z")
}

// State returns the domain state stored under key, creating it with init on
// first use. Call it from handlers (under the lock) or inside Do.
func State[T any](f *FakeAPI, key string, init func() T) T {
	if v, ok := f.state[key]; ok {
		typed, ok := v.(T)
		if !ok {
			f.t.Fatalf("acctest: fake state %q holds %T, not the requested type", key, v)
		}
		return typed
	}
	v := init()
	f.state[key] = v
	return v
}

// RegisterLookup lets other domains validate references to kind
// ("monitor", "heartbeat", "escalation_policy", "on_call_schedule",
// "notification_channel", "data_source", "status_page_section", …).
// fn returns the object's display name.
func (f *FakeAPI) RegisterLookup(kind string, fn func(id string) (name string, ok bool)) {
	f.lookups[kind] = fn
}

// Lookup resolves a reference registered by another domain. An unregistered
// kind resolves nothing (the referencing domain then answers 400, like the
// platform does for an unknown id).
func (f *FakeAPI) Lookup(kind, id string) (string, bool) {
	fn, ok := f.lookups[kind]
	if !ok {
		return "", false
	}
	return fn(id)
}

// RegisterReferrer lets a domain report who references an object of another
// domain (e.g. escalation policies targeting an on-call schedule).
func (f *FakeAPI) RegisterReferrer(fn func(kind, id string) []string) {
	f.referrers = append(f.referrers, fn)
}

// ReferencedBy lists the display names of the objects referencing (kind, id).
func (f *FakeAPI) ReferencedBy(kind, id string) []string {
	var out []string
	for _, fn := range f.referrers {
		out = append(out, fn(kind, id)...)
	}
	sort.Strings(out)
	return out
}

// ── HTTP helpers ───────────────────────────────────────────────────────────

// ReadJSON decodes the request body into v; on failure it answers 400 and
// returns false.
func ReadJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// WriteJSON answers status with v as JSON (nothing for 204).
func WriteJSON(w http.ResponseWriter, status int, v any) {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError answers a NestJS-shaped error. A 400 carries `message` as an
// array (like the ValidationPipe), other statuses as a string.
func WriteError(w http.ResponseWriter, status int, messages ...string) {
	body := map[string]any{"statusCode": status, "error": http.StatusText(status)}
	switch {
	case status == http.StatusBadRequest:
		body["message"] = messages
	case len(messages) > 0:
		body["message"] = strings.Join(messages, "; ")
	}
	WriteJSON(w, status, body)
}

// NotFound answers the platform's 404 for an object of the given label.
func NotFound(w http.ResponseWriter, label, id string) {
	WriteError(w, http.StatusNotFound, fmt.Sprintf("%s %s not found", label, id))
}

// IsUUID reports whether s looks like a UUID (what ParseUUIDPipe accepts).
func IsUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
	}
	return true
}

// PathID returns the {name} path value after checking it is a UUID; on a
// malformed id it answers the ParseUUIDPipe 400 and returns false.
func PathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := r.PathValue(name)
	if !IsUUID(id) {
		WriteError(w, http.StatusBadRequest, "Validation failed (uuid is expected)")
		return "", false
	}
	return id, true
}
