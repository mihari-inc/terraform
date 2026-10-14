package statuspage

import (
	"context"
	"net/url"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// ── Wire types: /v1/uptime/status-pages ────────────────────────────────────

// StatusPage is the API view of a status page.
type StatusPage struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Slug              string        `json:"slug"`
	Subdomain         *string       `json:"subdomain"`
	CustomDomain      *string       `json:"customDomain"`
	PublicURL         *string       `json:"publicUrl"`
	Headline          *string       `json:"headline"`
	WebsiteURL        *string       `json:"websiteUrl"`
	DefaultLocale     string        `json:"defaultLocale"`
	Locales           []string      `json:"locales"`
	BrandColor        *string       `json:"brandColor"`
	BrandColorTo      *string       `json:"brandColorTo"`
	IsPublic          bool          `json:"isPublic"`
	PasswordProtected bool          `json:"passwordProtected"`
	AllowedIPs        []string      `json:"allowedIps"`
	Theme             string        `json:"theme"`
	CustomCSS         *string       `json:"customCss"`
	HideWatermark     bool          `json:"hideWatermark"`
	ShowOverallBanner bool          `json:"showOverallBanner"`
	ShowUptimeHistory bool          `json:"showUptimeHistory"`
	ShowUptimePct     bool          `json:"showUptimePct"`
	ShowResponseTimes bool          `json:"showResponseTimes"`
	HistoryWindow     int64         `json:"historyWindow"`
	Noindex           bool          `json:"noindex"`
	Announcement      *Announcement `json:"announcement"`
	MetaTitle         *string       `json:"metaTitle"`
	MetaDescription   *string       `json:"metaDescription"`
	CreatedAt         string        `json:"createdAt"`
	UpdatedAt         string        `json:"updatedAt"`
}

// Announcement is the banner shown on top of a status page.
type Announcement struct {
	Enabled bool   `json:"enabled"`
	Text    string `json:"text"`
	Level   string `json:"level"`
}

// StatusPageRequest is the body of POST and PATCH /v1/uptime/status-pages.
// Unset fields are omitted (PATCH: unchanged; POST: server default).
type StatusPageRequest struct {
	Name              client.Opt[string]       `json:"name,omitzero"`
	Slug              client.Opt[string]       `json:"slug,omitzero"`
	Subdomain         client.Opt[string]       `json:"subdomain,omitzero"`
	Headline          client.Opt[string]       `json:"headline,omitzero"`
	WebsiteURL        client.Opt[string]       `json:"websiteUrl,omitzero"`
	BrandColor        client.Opt[string]       `json:"brandColor,omitzero"`
	BrandColorTo      client.Opt[string]       `json:"brandColorTo,omitzero"`
	CustomCSS         client.Opt[string]       `json:"customCss,omitzero"`
	MetaTitle         client.Opt[string]       `json:"metaTitle,omitzero"`
	MetaDescription   client.Opt[string]       `json:"metaDescription,omitzero"`
	DefaultLocale     client.Opt[string]       `json:"defaultLocale,omitzero"`
	Locales           client.Opt[[]string]     `json:"locales,omitzero"`
	IsPublic          client.Opt[bool]         `json:"isPublic,omitzero"`
	HideWatermark     client.Opt[bool]         `json:"hideWatermark,omitzero"`
	ShowOverallBanner client.Opt[bool]         `json:"showOverallBanner,omitzero"`
	ShowUptimeHistory client.Opt[bool]         `json:"showUptimeHistory,omitzero"`
	ShowUptimePct     client.Opt[bool]         `json:"showUptimePct,omitzero"`
	ShowResponseTimes client.Opt[bool]         `json:"showResponseTimes,omitzero"`
	Noindex           client.Opt[bool]         `json:"noindex,omitzero"`
	Theme             client.Opt[string]       `json:"theme,omitzero"`
	HistoryWindow     client.Opt[int64]        `json:"historyWindow,omitzero"`
	Announcement      client.Opt[Announcement] `json:"announcement,omitzero"`
	// Password is write-only: a non-empty value sets it, "" clears it.
	Password   client.Opt[string]   `json:"password,omitzero"`
	AllowedIPs client.Opt[[]string] `json:"allowedIps,omitzero"`
}

// ── Wire types: sections ───────────────────────────────────────────────────

// Section is the API view of a status page section.
type Section struct {
	ID           string `json:"id"`
	StatusPageID string `json:"statusPageId"`
	Title        string `json:"title"`
	Collapsible  bool   `json:"collapsible"`
	Position     int64  `json:"position"`
	CreatedAt    string `json:"createdAt"`
}

// SectionRequest is the body of POST and PATCH .../sections.
type SectionRequest struct {
	Title       client.Opt[string] `json:"title,omitzero"`
	Collapsible client.Opt[bool]   `json:"collapsible,omitzero"`
	// Position omitted on create appends the section after the existing ones.
	Position client.Opt[int64] `json:"position,omitzero"`
}

// ── Wire types: components ─────────────────────────────────────────────────

// Source types of a component.
const (
	SourceMonitor   = "monitor"
	SourceHeartbeat = "heartbeat"
)

// ComponentSource links a component to the monitor or heartbeat whose live
// state it displays.
type ComponentSource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Component is the API view of a status page component.
type Component struct {
	ID           string           `json:"id"`
	StatusPageID string           `json:"statusPageId"`
	SectionID    *string          `json:"sectionId"`
	Name         string           `json:"name"`
	DisplayName  *string          `json:"displayName"`
	Description  *string          `json:"description"`
	Visible      bool             `json:"visible"`
	Position     int64            `json:"position"`
	Status       string           `json:"status"`
	Source       *ComponentSource `json:"source"`
	CreatedAt    string           `json:"createdAt"`
}

// ComponentRequest is the body of POST and PATCH .../components.
type ComponentRequest struct {
	Name        client.Opt[string]          `json:"name,omitzero"`
	DisplayName client.Opt[string]          `json:"displayName,omitzero"`
	Description client.Opt[string]          `json:"description,omitzero"`
	SectionID   client.Opt[string]          `json:"sectionId,omitzero"`
	Visible     client.Opt[bool]            `json:"visible,omitzero"`
	Position    client.Opt[int64]           `json:"position,omitzero"`
	Status      client.Opt[string]          `json:"status,omitzero"`
	Source      client.Opt[ComponentSource] `json:"source,omitzero"`
}

// ── Calls ──────────────────────────────────────────────────────────────────

func pagesPath(segments ...string) string {
	return client.Path(append([]string{"v1", "uptime", "status-pages"}, segments...)...)
}

// ListStatusPages lists the organization's status pages (name order). A
// non-empty slug filters on an exact slug match server-side.
func ListStatusPages(ctx context.Context, c *client.Client, slug string) ([]StatusPage, error) {
	q := url.Values{}
	if slug != "" {
		q.Set("slug", slug)
	}
	var out []StatusPage
	if err := c.Get(ctx, pagesPath(), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetStatusPage reads one status page (404 → client.IsNotFound).
func GetStatusPage(ctx context.Context, c *client.Client, id string) (*StatusPage, error) {
	var out StatusPage
	if err := c.Get(ctx, pagesPath(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateStatusPage creates a status page (consumes the status page quota).
func CreateStatusPage(ctx context.Context, c *client.Client, body StatusPageRequest) (*StatusPage, error) {
	var out StatusPage
	if err := c.Post(ctx, pagesPath(), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateStatusPage patches a status page.
func UpdateStatusPage(ctx context.Context, c *client.Client, id string, body StatusPageRequest) (*StatusPage, error) {
	var out StatusPage
	if err := c.Patch(ctx, pagesPath(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteStatusPage deletes a status page with its sections and components.
func DeleteStatusPage(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, pagesPath(id))
}

// ListSections lists a page's sections (position, then creation order).
func ListSections(ctx context.Context, c *client.Client, pageID string) ([]Section, error) {
	var out []Section
	if err := c.Get(ctx, pagesPath(pageID, "sections"), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSection reads one section of a page.
func GetSection(ctx context.Context, c *client.Client, pageID, id string) (*Section, error) {
	var out Section
	if err := c.Get(ctx, pagesPath(pageID, "sections", id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSection adds a section to a page.
func CreateSection(ctx context.Context, c *client.Client, pageID string, body SectionRequest) (*Section, error) {
	var out Section
	if err := c.Post(ctx, pagesPath(pageID, "sections"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSection patches a section.
func UpdateSection(ctx context.Context, c *client.Client, pageID, id string, body SectionRequest) (*Section, error) {
	var out Section
	if err := c.Patch(ctx, pagesPath(pageID, "sections", id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSection deletes a section; its components become unsectioned.
func DeleteSection(ctx context.Context, c *client.Client, pageID, id string) error {
	return c.Delete(ctx, pagesPath(pageID, "sections", id))
}

// ListComponents lists a page's components.
func ListComponents(ctx context.Context, c *client.Client, pageID string) ([]Component, error) {
	var out []Component
	if err := c.Get(ctx, pagesPath(pageID, "components"), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetComponent reads one component of a page.
func GetComponent(ctx context.Context, c *client.Client, pageID, id string) (*Component, error) {
	var out Component
	if err := c.Get(ctx, pagesPath(pageID, "components", id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateComponent adds a component to a page.
func CreateComponent(ctx context.Context, c *client.Client, pageID string, body ComponentRequest) (*Component, error) {
	var out Component
	if err := c.Post(ctx, pagesPath(pageID, "components"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateComponent patches a component.
func UpdateComponent(ctx context.Context, c *client.Client, pageID, id string, body ComponentRequest) (*Component, error) {
	var out Component
	if err := c.Patch(ctx, pagesPath(pageID, "components", id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteComponent deletes a component.
func DeleteComponent(ctx context.Context, c *client.Client, pageID, id string) error {
	return c.Delete(ctx, pagesPath(pageID, "components", id))
}
