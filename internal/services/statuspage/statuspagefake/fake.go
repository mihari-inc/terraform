// Package statuspagefake mirrors the `/v1/uptime/status-pages` API (pages,
// sections, components) for the provider's Terraform-level tests.
//
// It is an independent reading of the API contract: it must not import the
// statuspage package, so a wire mistake there (a json tag, a null sent where
// the API expects a value) fails the tests instead of being mirrored.
package statuspagefake

import (
	"net/http"
	"sort"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	stateKey   = "statuspage"
	statusRoot = "status.mihari.test"
)

// store is the fake's state, guarded by the FakeAPI lock.
type store struct {
	pages      map[string]*page
	sections   map[string]*section
	components map[string]*component
	// freePlan makes the organization a Free one: one status page at most,
	// and no password protection or IP allow-list (403, like the platform).
	freePlan bool
}

type announcement struct {
	Enabled bool   `json:"enabled"`
	Text    string `json:"text"`
	Level   string `json:"level"`
}

type page struct {
	ID                string
	Name              string
	Slug              string
	Subdomain         *string
	CustomDomain      *string
	Headline          *string
	WebsiteURL        *string
	DefaultLocale     string
	Locales           []string
	BrandColor        *string
	BrandColorTo      *string
	IsPublic          bool
	Password          *string
	PasswordWrites    int
	AllowedIPs        []string
	Theme             string
	CustomCSS         *string
	HideWatermark     bool
	ShowOverallBanner bool
	ShowUptimeHistory bool
	ShowUptimePct     bool
	ShowResponseTimes bool
	HistoryWindow     int
	Noindex           bool
	Announcement      *announcement
	MetaTitle         *string
	MetaDescription   *string
	CreatedAt         string
	UpdatedAt         string
}

type section struct {
	ID           string
	StatusPageID string
	Title        string
	Collapsible  bool
	Position     int
	CreatedAt    string
}

type source struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type component struct {
	ID           string
	StatusPageID string
	SectionID    *string
	Name         string
	DisplayName  *string
	Description  *string
	Visible      bool
	Position     int
	Status       string
	Source       *source
	CreatedAt    string
}

func state(f *acctest.FakeAPI) *store {
	return acctest.State(f, stateKey, func() *store {
		return &store{
			pages:      map[string]*page{},
			sections:   map[string]*section{},
			components: map[string]*component{},
		}
	})
}

// Register installs the status page routes and the "status_page" and
// "status_page_section" lookups.
func Register(f *acctest.FakeAPI) {
	f.RegisterLookup("status_page", func(id string) (string, bool) {
		p, ok := state(f).pages[strings.ToLower(id)]
		if !ok {
			return "", false
		}
		return p.Name, true
	})
	f.RegisterLookup("status_page_section", func(id string) (string, bool) {
		s, ok := state(f).sections[strings.ToLower(id)]
		if !ok {
			return "", false
		}
		return s.Title, true
	})

	const base = "/v1/uptime/status-pages"
	f.Handle("GET "+base, func(w http.ResponseWriter, r *http.Request) { listPages(f, w, r) })
	f.Handle("POST "+base, func(w http.ResponseWriter, r *http.Request) { createPage(f, w, r) })
	f.Handle("GET "+base+"/{id}", func(w http.ResponseWriter, r *http.Request) { getPage(f, w, r) })
	f.Handle("PATCH "+base+"/{id}", func(w http.ResponseWriter, r *http.Request) { updatePage(f, w, r) })
	f.Handle("DELETE "+base+"/{id}", func(w http.ResponseWriter, r *http.Request) { deletePage(f, w, r) })

	f.Handle("GET "+base+"/{id}/sections", func(w http.ResponseWriter, r *http.Request) { listSections(f, w, r) })
	f.Handle("POST "+base+"/{id}/sections", func(w http.ResponseWriter, r *http.Request) { createSection(f, w, r) })
	f.Handle("GET "+base+"/{id}/sections/{sectionId}", func(w http.ResponseWriter, r *http.Request) { getSection(f, w, r) })
	f.Handle("PATCH "+base+"/{id}/sections/{sectionId}", func(w http.ResponseWriter, r *http.Request) { updateSection(f, w, r) })
	f.Handle("DELETE "+base+"/{id}/sections/{sectionId}", func(w http.ResponseWriter, r *http.Request) { deleteSection(f, w, r) })

	f.Handle("GET "+base+"/{id}/components", func(w http.ResponseWriter, r *http.Request) { listComponents(f, w, r) })
	f.Handle("POST "+base+"/{id}/components", func(w http.ResponseWriter, r *http.Request) { createComponent(f, w, r) })
	f.Handle("GET "+base+"/{id}/components/{componentId}", func(w http.ResponseWriter, r *http.Request) { getComponent(f, w, r) })
	f.Handle("PATCH "+base+"/{id}/components/{componentId}", func(w http.ResponseWriter, r *http.Request) { updateComponent(f, w, r) })
	f.Handle("DELETE "+base+"/{id}/components/{componentId}", func(w http.ResponseWriter, r *http.Request) { deleteComponent(f, w, r) })
}

// ── Test helpers (call outside handlers: they take the fake's lock) ────────

// Password returns the plain-text password the fake received for a page
// (the real API stores a hash and never returns it).
func Password(f *acctest.FakeAPI, pageID string) (password string, set bool) {
	f.Do(func() {
		if p, ok := state(f).pages[pageID]; ok && p.Password != nil {
			password, set = *p.Password, true
		}
	})
	return password, set
}

// PasswordWrites counts the non-empty passwords the fake received for a page
// (each one re-hashes the password and signs visitors out on the platform).
func PasswordWrites(f *acctest.FakeAPI, pageID string) int {
	var n int
	f.Do(func() {
		if p, ok := state(f).pages[pageID]; ok {
			n = p.PasswordWrites
		}
	})
	return n
}

// SetCustomDomain simulates a custom domain becoming active for a page (the
// claim/verify flow is not part of the `/v1` contract).
func SetCustomDomain(f *acctest.FakeAPI, pageID, hostname string) {
	f.Do(func() {
		if p, ok := state(f).pages[pageID]; ok {
			h := hostname
			p.CustomDomain = &h
		}
	})
}

// SetFreePlan switches the fake organization to the Free plan (true) or the
// Platform plan (false, the default). On Free, a second status page is a 403
// (quota) and enabling password protection or the IP allow-list is a 403.
func SetFreePlan(f *acctest.FakeAPI, free bool) {
	f.Do(func() { state(f).freePlan = free })
}

// PageCount returns the number of pages the fake holds.
func PageCount(f *acctest.FakeAPI) int {
	var n int
	f.Do(func() { n = len(state(f).pages) })
	return n
}

// ── ordering helpers ───────────────────────────────────────────────────────

func (s *store) pageSections(pageID string) []*section {
	out := []*section{}
	for _, sec := range s.sections {
		if sec.StatusPageID == pageID {
			out = append(out, sec)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}

func (s *store) pageComponents(pageID string) []*component {
	out := []*component{}
	for _, c := range s.components {
		if c.StatusPageID == pageID {
			out = append(out, c)
		}
	}
	sectionKey := func(c *component) string {
		if c.SectionID == nil {
			return "~" // unsectioned last
		}
		return *c.SectionID
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ka, kb := sectionKey(a), sectionKey(b); ka != kb {
			return ka < kb
		}
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		return a.CreatedAt < b.CreatedAt
	})
	return out
}
