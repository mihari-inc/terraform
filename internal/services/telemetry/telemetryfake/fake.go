// Package telemetryfake mirrors the telemetry part of the Mihari `/v1` API
// (CONTRACT §8) for the provider's Terraform-level tests:
//
//	/v1/telemetry/sources       telemetry sources   (kind "telemetry")
//	/v1/errors/applications     error applications  (kind "error_tracking")
//
// Both prefixes serve the same platform object with a FIXED kind, so an id of
// the other kind answers 404. The fake is an independent reading of the
// contract: it deliberately does not import the provider's telemetry package,
// so a wire mistake in the provider (a json tag, a missing field) fails the
// tests instead of being mirrored.
package telemetryfake

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	stateKey = "telemetry"

	kindTelemetry     = "telemetry"
	kindErrorTracking = "error_tracking"

	// LookupKind is the reference kind other domains validate data source ids
	// against (monitor data_source_ids, …).
	LookupKind = "data_source"

	tokenPrefixLen = 18
	dsnHost        = "platform.mihari.test"
)

// Signals and protocols in the platform's enum order.
var (
	signalOrder   = []string{"logs", "metrics", "traces", "errors"}
	protocolOrder = map[string][]string{
		"logs":    {"otlp", "vector"},
		"metrics": {"otlp", "prometheus"},
		"traces":  {"otlp"},
		"errors":  {"sentry"},
	}
	// Platforms are the ErrorPlatform enum values.
	Platforms = []string{
		"node", "browser", "python", "go", "rust", "ruby", "java", "php",
		"dotnet", "elixir", "next", "swift", "android",
	}
)

// Source is one stored data source (either kind). The plaintext token is
// never stored, like on the platform (only its prefix).
type Source struct {
	ID          string
	Kind        string
	Name        string
	Slug        string
	Description *string
	Environment string
	Signals     []string
	Platform    *string
	Paused      bool
	TokenPrefix string
	PublicKey   string
	LastEventAt *string
	CreatedAt   string
	UpdatedAt   string
}

type store struct {
	byID map[string]*Source
}

func state(f *acctest.FakeAPI) *store {
	return acctest.State(f, stateKey, func() *store { return &store{byID: map[string]*Source{}} })
}

// Lookup returns the stored source with id (any kind). Call it inside f.Do.
func Lookup(f *acctest.FakeAPI, id string) (*Source, bool) {
	s, ok := state(f).byID[id]
	return s, ok
}

type route struct {
	kind  string
	base  string
	label string
}

var routes = []route{
	{kind: kindTelemetry, base: "/v1/telemetry/sources", label: "Telemetry source"},
	{kind: kindErrorTracking, base: "/v1/errors/applications", label: "Error application"},
}

// Register installs the telemetry routes and the "data_source" lookup.
func Register(f *acctest.FakeAPI) {
	f.RegisterLookup(LookupKind, func(id string) (string, bool) {
		s, ok := state(f).byID[id]
		if !ok {
			return "", false
		}
		return s.Name, true
	})
	for _, rt := range routes {
		f.Handle("GET "+rt.base, rt.list(f))
		f.Handle("POST "+rt.base, rt.create(f))
		f.Handle("GET "+rt.base+"/{id}", rt.get(f))
		f.Handle("PATCH "+rt.base+"/{id}", rt.patch(f))
		f.Handle("POST "+rt.base+"/{id}/rotate-token", rt.rotate(f))
		f.Handle("DELETE "+rt.base+"/{id}", rt.remove(f))
	}
}

func (rt route) find(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (*Source, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return nil, false
	}
	s, found := state(f).byID[id]
	if !found || s.Kind != rt.kind {
		acctest.NotFound(w, rt.label, id)
		return nil, false
	}
	return s, true
}

func (rt route) list(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		out := []view{}
		for _, s := range state(f).byID {
			if s.Kind != rt.kind {
				continue
			}
			if name != "" && s.Name != name {
				continue
			}
			out = append(out, toView(s))
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Name != out[j].Name {
				return out[i].Name < out[j].Name
			}
			return out[i].CreatedAt < out[j].CreatedAt
		})
		acctest.WriteJSON(w, http.StatusOK, out)
	}
}

func (rt route) get(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s, ok := rt.find(f, w, r); ok {
			acctest.WriteJSON(w, http.StatusOK, toView(s))
		}
	}
}

func (rt route) create(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodeInput(w, r, rt.kind, true)
		if !ok {
			return
		}
		token := newToken()
		now := f.Now()
		s := &Source{
			ID:          f.NewID(),
			Kind:        rt.kind,
			Name:        *in.name,
			Slug:        uniqueSlug(state(f), *in.name),
			Environment: "production",
			TokenPrefix: prefixOf(token),
			PublicKey:   randomHex(16),
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		in.apply(s)
		switch {
		case rt.kind == kindErrorTracking:
			s.Signals = []string{"errors"}
		case s.Signals == nil:
			s.Signals = []string{"logs"}
		}
		state(f).byID[s.ID] = s
		acctest.WriteJSON(w, http.StatusCreated, withToken{view: toView(s), IngestToken: token})
	}
}

func (rt route) patch(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := rt.find(f, w, r)
		if !ok {
			return
		}
		in, ok := decodeInput(w, r, rt.kind, false)
		if !ok {
			return
		}
		in.apply(s)
		s.UpdatedAt = f.Now()
		acctest.WriteJSON(w, http.StatusOK, toView(s))
	}
}

func (rt route) rotate(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := rt.find(f, w, r)
		if !ok {
			return
		}
		token := newToken()
		s.TokenPrefix = prefixOf(token) // the public key never changes
		s.UpdatedAt = f.Now()
		acctest.WriteJSON(w, http.StatusOK, withToken{view: toView(s), IngestToken: token})
	}
}

func (rt route) remove(f *acctest.FakeAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := rt.find(f, w, r)
		if !ok {
			return
		}
		delete(state(f).byID, s.ID)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	}
}

// ── response shape ─────────────────────────────────────────────────────────

type view struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description *string  `json:"description"`
	Environment string   `json:"environment"`
	Signals     []string `json:"signals"`
	Protocols   []string `json:"protocols"`
	Platform    *string  `json:"platform"`
	Paused      bool     `json:"paused"`
	TokenPrefix string   `json:"tokenPrefix"`
	PublicKey   string   `json:"publicKey"`
	DSN         *string  `json:"dsn"`
	LastEventAt *string  `json:"lastEventAt"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// withToken is the create / rotate-token answer: the view plus the plaintext
// token, returned only there.
type withToken struct {
	view
	IngestToken string `json:"ingestToken"`
}

func toView(s *Source) view {
	v := view{
		ID:          s.ID,
		Name:        s.Name,
		Slug:        s.Slug,
		Description: s.Description,
		Environment: s.Environment,
		Signals:     append([]string{}, s.Signals...),
		Protocols:   protocolsFor(s.Signals),
		Platform:    s.Platform,
		Paused:      s.Paused,
		TokenPrefix: s.TokenPrefix,
		PublicKey:   s.PublicKey,
		LastEventAt: s.LastEventAt,
		CreatedAt:   s.CreatedAt,
		UpdatedAt:   s.UpdatedAt,
	}
	if s.Kind == kindErrorTracking {
		dsn := fmt.Sprintf("https://%s@%s/v1/ingest/sentry/%d", s.PublicKey, dsnHost, projectID(s.PublicKey))
		v.DSN = &dsn
	}
	return v
}

// ── derivations ────────────────────────────────────────────────────────────

func inEnumOrder(signals []string) []string {
	out := []string{}
	for _, candidate := range signalOrder {
		for _, s := range signals {
			if s == candidate {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// protocolsFor is the order-stable union of each signal's protocols.
func protocolsFor(signals []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range signals {
		for _, p := range protocolOrder[s] {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

func newToken() string { return "mih_ingest_" + randomHex(20) }

func prefixOf(token string) string { return token[:tokenPrefixLen] + "…" }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand never fails on supported platforms; keep the fake usable.
		for i := range b {
			b[i] = byte(i)
		}
	}
	return hex.EncodeToString(b)
}

func projectID(publicKey string) int64 {
	if len(publicKey) < 8 {
		return 1
	}
	n, err := strconv.ParseInt(publicKey[:8], 16, 64)
	if err != nil || n <= 0 {
		return 1
	}
	return n
}

func kebab(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	return out
}

// uniqueSlug: kebab of the name, suffixed on collision within the organization
// (both kinds share the namespace, like on the platform).
func uniqueSlug(st *store, name string) string {
	base := kebab(name)
	if base == "" {
		base = "source"
	}
	taken := func(candidate string) bool {
		for _, s := range st.byID {
			if s.Slug == candidate {
				return true
			}
		}
		return false
	}
	candidate := base
	for taken(candidate) {
		candidate = base + "-" + randomHex(2)
	}
	return candidate
}
