package statuspagefake

import (
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

var (
	dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	locale   = regexp.MustCompile(`^[a-zA-Z0-9-]{2,10}$`)
)

func pageJSON(p *page) map[string]any {
	label := p.Slug
	if p.Subdomain != nil {
		label = *p.Subdomain
	}
	publicURL := "https://" + label + "." + statusRoot
	var customDomain *string
	if p.CustomDomain != nil && p.IsPublic {
		customDomain = p.CustomDomain
		publicURL = "https://" + *p.CustomDomain
	}
	var ann any
	if p.Announcement != nil {
		ann = *p.Announcement
	}
	return map[string]any{
		"id":                p.ID,
		"name":              p.Name,
		"slug":              p.Slug,
		"subdomain":         p.Subdomain,
		"customDomain":      customDomain,
		"publicUrl":         publicURL,
		"headline":          p.Headline,
		"websiteUrl":        p.WebsiteURL,
		"defaultLocale":     p.DefaultLocale,
		"locales":           append([]string{}, p.Locales...),
		"brandColor":        p.BrandColor,
		"brandColorTo":      p.BrandColorTo,
		"isPublic":          p.IsPublic,
		"passwordProtected": p.Password != nil,
		"allowedIps":        append([]string{}, p.AllowedIPs...),
		"theme":             p.Theme,
		"customCss":         p.CustomCSS,
		"hideWatermark":     p.HideWatermark,
		"showOverallBanner": p.ShowOverallBanner,
		"showUptimeHistory": p.ShowUptimeHistory,
		"showUptimePct":     p.ShowUptimePct,
		"showResponseTimes": p.ShowResponseTimes,
		"historyWindow":     p.HistoryWindow,
		"noindex":           p.Noindex,
		"announcement":      ann,
		"metaTitle":         p.MetaTitle,
		"metaDescription":   p.MetaDescription,
		"createdAt":         p.CreatedAt,
		"updatedAt":         p.UpdatedAt,
	}
}

func listPages(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("slug")
	pages := []*page{}
	for _, p := range state(f).pages {
		if slug == "" || p.Slug == slug {
			pages = append(pages, p)
		}
	}
	sort.Slice(pages, func(i, j int) bool {
		if pages[i].Name != pages[j].Name {
			return pages[i].Name < pages[j].Name
		}
		return pages[i].CreatedAt < pages[j].CreatedAt
	})
	out := make([]map[string]any, 0, len(pages))
	for _, p := range pages {
		out = append(out, pageJSON(p))
	}
	acctest.WriteJSON(w, http.StatusOK, out)
}

// findPage resolves the {id} path value (400 on a non-uuid, 404 if unknown).
func findPage(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (*page, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return nil, false
	}
	id = strings.ToLower(id) // uuid columns compare case-insensitively
	p, found := state(f).pages[id]
	if !found {
		acctest.NotFound(w, "Status page", id)
		return nil, false
	}
	return p, true
}

func getPage(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	if p, ok := findPage(f, w, r); ok {
		acctest.WriteJSON(w, http.StatusOK, pageJSON(p))
	}
}

func createPage(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r)
	if !ok {
		return
	}
	st := state(f)
	if st.freePlan && len(st.pages) >= 1 {
		acctest.WriteError(w, http.StatusForbidden, "Quota exceeded: status pages (1/1 on the Free plan)")
		return
	}
	var e errs
	p := &page{
		DefaultLocale: "en", Locales: []string{"en"}, IsPublic: true, AllowedIPs: []string{},
		Theme: "system", ShowOverallBanner: true, ShowUptimeHistory: true, ShowUptimePct: true, HistoryWindow: 90,
	}
	if name, present := in.name("name", &e); !present {
		e.add("name must be a string")
	} else if name != nil {
		p.Name = *name
	}
	if slug, present := in.str("slug", false, &e); !present {
		e.add("slug must be a string")
	} else if slug != nil {
		if !dnsLabel.MatchString(*slug) {
			e.add("slug must be a lowercase DNS label")
		}
		p.Slug = *slug
	}
	applySettings(in, p, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	if msg := planGate(st, &page{}, p); msg != "" {
		acctest.WriteError(w, http.StatusForbidden, msg)
		return
	}
	if msg := slugConflict(st, p); msg != "" {
		acctest.WriteError(w, http.StatusConflict, msg)
		return
	}
	if msg := subdomainConflict(st, p); msg != "" {
		acctest.WriteError(w, http.StatusConflict, msg)
		return
	}
	p.ID = f.NewID()
	p.CreatedAt = f.Now()
	p.UpdatedAt = p.CreatedAt
	state(f).pages[p.ID] = p
	acctest.WriteJSON(w, http.StatusCreated, pageJSON(p))
}

func updatePage(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	current, ok := findPage(f, w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var e errs
	next := *current
	next.Locales = append([]string{}, current.Locales...)
	next.AllowedIPs = append([]string{}, current.AllowedIPs...)
	if name, present := in.name("name", &e); present && name != nil {
		next.Name = *name
	}
	if in.present("slug") {
		if slug, _ := in.str("slug", true, &e); slug == nil || *slug != current.Slug {
			e.add("slug is immutable")
		}
	}
	applySettings(in, &next, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	if msg := planGate(state(f), current, &next); msg != "" {
		acctest.WriteError(w, http.StatusForbidden, msg)
		return
	}
	// Like the platform, only a subdomain present in the body is re-checked.
	if in.present("subdomain") {
		if msg := subdomainConflict(state(f), &next); msg != "" {
			acctest.WriteError(w, http.StatusConflict, msg)
			return
		}
	}
	next.UpdatedAt = f.Now()
	*current = next
	acctest.WriteJSON(w, http.StatusOK, pageJSON(current))
}

func deletePage(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	p, ok := findPage(f, w, r)
	if !ok {
		return
	}
	s := state(f)
	for id, sec := range s.sections {
		if sec.StatusPageID == p.ID {
			delete(s.sections, id)
		}
	}
	for id, c := range s.components {
		if c.StatusPageID == p.ID {
			delete(s.components, id)
		}
	}
	delete(s.pages, p.ID)
	acctest.WriteJSON(w, http.StatusNoContent, nil)
}

// slugConflict applies the global slug rules of create: a slug is unique
// across every organization and must not be another page's subdomain (the
// vanity resolver matches slugs first, it would take over that page's host).
func slugConflict(s *store, p *page) string {
	for _, other := range s.pages {
		if other.Slug == p.Slug {
			return "slug is already in use"
		}
		if other.Subdomain != nil && *other.Subdomain == p.Slug {
			return "slug is already in use as another status page's subdomain"
		}
	}
	return ""
}

// subdomainConflict: a subdomain must not be another page's slug or
// subdomain (a page may reuse its own slug).
func subdomainConflict(s *store, p *page) string {
	if p.Subdomain == nil {
		return ""
	}
	for _, other := range s.pages {
		if other.ID == p.ID {
			continue
		}
		if other.Slug == *p.Subdomain || (other.Subdomain != nil && *other.Subdomain == *p.Subdomain) {
			return "subdomain is already in use"
		}
	}
	return ""
}

// planGate refuses, on the Free plan, to TURN ON a paid add-on (turning one
// off, or keeping it, is always allowed — e.g. after a downgrade).
func planGate(s *store, before, after *page) string {
	if !s.freePlan {
		return ""
	}
	if after.Password != nil && before.Password == nil {
		return "Status page — password protection is available on the Platform plan"
	}
	if len(after.AllowedIPs) > 0 && len(before.AllowedIPs) == 0 {
		return "Status page — IP allowlist is available on the Platform plan"
	}
	return ""
}

// applySettings applies the optional settings shared by create and update.
func applySettings(in fields, p *page, e *errs) {
	if in.present("customHead") {
		e.add("customHead is not accepted by the API")
	}
	if v, present := in.nullableText("subdomain", e); present {
		if v != nil && !dnsLabel.MatchString(*v) {
			e.add("subdomain must be a lowercase DNS label")
		}
		p.Subdomain = v
	}
	for key, dst := range map[string]**string{
		"headline": &p.Headline, "websiteUrl": &p.WebsiteURL, "brandColor": &p.BrandColor,
		"brandColorTo": &p.BrandColorTo, "customCss": &p.CustomCSS, "metaTitle": &p.MetaTitle,
		"metaDescription": &p.MetaDescription,
	} {
		if v, present := in.nullableText(key, e); present {
			*dst = v
		}
	}
	for key, dst := range map[string]*bool{
		"isPublic": &p.IsPublic, "hideWatermark": &p.HideWatermark, "showOverallBanner": &p.ShowOverallBanner,
		"showUptimeHistory": &p.ShowUptimeHistory, "showUptimePct": &p.ShowUptimePct,
		"showResponseTimes": &p.ShowResponseTimes, "noindex": &p.Noindex,
	} {
		if v, present := in.boolean(key, e); present {
			*dst = v
		}
	}
	if v, present := in.str("theme", false, e); present && v != nil {
		if !oneOf(*v, "light", "dark", "system") {
			e.add("theme must be one of the following values: light, dark, system")
		}
		p.Theme = *v
	}
	if v, present := in.integer("historyWindow", 0, e); present {
		if !oneOf(v, 7, 30, 90) {
			e.add("historyWindow must be one of the following values: 7, 30, 90")
		}
		p.HistoryWindow = v
	}
	applyLocales(in, p, e)
	applyAnnouncement(in, p, e)
	applyProtection(in, p, e)
}

func applyLocales(in fields, p *page, e *errs) {
	if v, present := in.str("defaultLocale", false, e); present && v != nil {
		if !locale.MatchString(*v) {
			e.add("defaultLocale must be a locale code")
		}
		p.DefaultLocale = *v
	}
	if v, present := in.strings("locales", e); present && v != nil {
		if len(v) == 0 {
			e.add("locales should not be empty")
		}
		seen := map[string]bool{}
		for _, l := range v {
			if !locale.MatchString(l) {
				e.add("locales: %q is not a locale code", l)
			}
			if seen[l] {
				e.add("All locales's elements must be unique")
			}
			seen[l] = true
		}
		p.Locales = v
	}
	if !oneOf(p.DefaultLocale, p.Locales...) {
		e.add("locales must contain defaultLocale (%s)", p.DefaultLocale)
	}
}

func applyAnnouncement(in fields, p *page, e *errs) {
	obj, present := in.object("announcement", e)
	if !present {
		return
	}
	if obj == nil {
		p.Announcement = nil
		return
	}
	a := announcement{Level: "info"}
	if v, ok := obj.boolean("enabled", e); ok {
		a.Enabled = v
	}
	if v, ok := obj.str("text", false, e); !ok {
		e.add("announcement.text must be a string")
	} else if v != nil {
		a.Text = *v
	}
	if v, ok := obj.str("level", false, e); ok && v != nil {
		if !oneOf(*v, "info", "warning", "critical") {
			e.add("announcement.level must be one of the following values: info, warning, critical")
		}
		a.Level = *v
	}
	p.Announcement = &a
}

func applyProtection(in fields, p *page, e *errs) {
	if v, present := in.str("password", true, e); present {
		if v == nil || *v == "" {
			p.Password = nil
		} else {
			// Re-hashed on every send on the platform (signs visitors out).
			p.Password = strPtr(*v)
			p.PasswordWrites++
		}
	}
	if in.isNull("allowedIps") {
		p.AllowedIPs = []string{} // null clears, like []
		return
	}
	if v, present := in.strings("allowedIps", e); present && v != nil {
		seen := map[string]bool{}
		for _, ip := range v {
			if !validIP(ip) {
				e.add("allowedIps must contain only IPv4/IPv6 addresses or CIDR ranges")
			}
			if seen[ip] {
				e.add("All allowedIps's elements must be unique")
			}
			seen[ip] = true
		}
		p.AllowedIPs = v
	}
}

func validIP(s string) bool {
	if strings.Contains(s, "/") {
		_, err := netip.ParsePrefix(s)
		return err == nil
	}
	_, err := netip.ParseAddr(s)
	return err == nil
}
