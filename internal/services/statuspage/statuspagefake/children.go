package statuspagefake

import (
	"net/http"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// ── sections ───────────────────────────────────────────────────────────────

func sectionJSON(s *section) map[string]any {
	return map[string]any{
		"id":           s.ID,
		"statusPageId": s.StatusPageID,
		"title":        s.Title,
		"collapsible":  s.Collapsible,
		"position":     s.Position,
		"createdAt":    s.CreatedAt,
	}
}

func findSection(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (*page, *section, bool) {
	p, ok := findPage(f, w, r)
	if !ok {
		return nil, nil, false
	}
	id, ok := acctest.PathID(w, r, "sectionId")
	if !ok {
		return nil, nil, false
	}
	id = strings.ToLower(id) // uuid columns compare case-insensitively
	s, found := state(f).sections[id]
	if !found || s.StatusPageID != p.ID {
		acctest.NotFound(w, "Section", id)
		return nil, nil, false
	}
	return p, s, true
}

func listSections(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	p, ok := findPage(f, w, r)
	if !ok {
		return
	}
	out := []map[string]any{}
	for _, s := range state(f).pageSections(p.ID) {
		out = append(out, sectionJSON(s))
	}
	acctest.WriteJSON(w, http.StatusOK, out)
}

func getSection(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	if _, s, ok := findSection(f, w, r); ok {
		acctest.WriteJSON(w, http.StatusOK, sectionJSON(s))
	}
}

func applySection(in fields, s *section, e *errs) {
	if v, present := in.name("title", e); present && v != nil {
		s.Title = *v
	}
	if v, present := in.boolean("collapsible", e); present {
		s.Collapsible = v
	}
	if v, present := in.integer("position", 0, e); present {
		s.Position = v
	}
}

func createSection(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	p, ok := findPage(f, w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var e errs
	// Default position = append after the existing sections (never renumbers).
	s := &section{StatusPageID: p.ID, Collapsible: true, Position: len(state(f).pageSections(p.ID))}
	if !in.present("title") {
		e.add("title must be a string")
	}
	applySection(in, s, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	s.ID = f.NewID()
	s.CreatedAt = f.Now()
	state(f).sections[s.ID] = s
	acctest.WriteJSON(w, http.StatusCreated, sectionJSON(s))
}

func updateSection(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	_, current, ok := findSection(f, w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var e errs
	next := *current
	applySection(in, &next, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	*current = next
	acctest.WriteJSON(w, http.StatusOK, sectionJSON(current))
}

func deleteSection(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	_, s, ok := findSection(f, w, r)
	if !ok {
		return
	}
	st := state(f)
	for _, c := range st.components {
		if c.SectionID != nil && *c.SectionID == s.ID {
			c.SectionID = nil
		}
	}
	delete(st.sections, s.ID)
	acctest.WriteJSON(w, http.StatusNoContent, nil)
}

// ── components ─────────────────────────────────────────────────────────────

func componentJSON(c *component) map[string]any {
	var src any
	if c.Source != nil {
		src = *c.Source
	}
	return map[string]any{
		"id":           c.ID,
		"statusPageId": c.StatusPageID,
		"sectionId":    c.SectionID,
		"name":         c.Name,
		"displayName":  c.DisplayName,
		"description":  c.Description,
		"visible":      c.Visible,
		"position":     c.Position,
		"status":       c.Status,
		"source":       src,
		"createdAt":    c.CreatedAt,
	}
}

func findComponent(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (*page, *component, bool) {
	p, ok := findPage(f, w, r)
	if !ok {
		return nil, nil, false
	}
	id, ok := acctest.PathID(w, r, "componentId")
	if !ok {
		return nil, nil, false
	}
	id = strings.ToLower(id)
	c, found := state(f).components[id]
	if !found || c.StatusPageID != p.ID {
		acctest.NotFound(w, "Component", id)
		return nil, nil, false
	}
	return p, c, true
}

func listComponents(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	p, ok := findPage(f, w, r)
	if !ok {
		return
	}
	out := []map[string]any{}
	for _, c := range state(f).pageComponents(p.ID) {
		out = append(out, componentJSON(c))
	}
	acctest.WriteJSON(w, http.StatusOK, out)
}

func getComponent(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	if _, c, ok := findComponent(f, w, r); ok {
		acctest.WriteJSON(w, http.StatusOK, componentJSON(c))
	}
}

func applyComponent(f *acctest.FakeAPI, in fields, c *component, e *errs) {
	if v, present := in.name("name", e); present && v != nil {
		c.Name = *v
	}
	if v, present := in.nullableText("displayName", e); present {
		if v != nil {
			lengthBetween(e, "displayName", *v, 0, maxName)
		}
		c.DisplayName = v
	}
	if v, present := in.nullableText("description", e); present {
		c.Description = v
	}
	if v, present := in.str("sectionId", true, e); present {
		switch {
		case v == nil:
			c.SectionID = nil
		case !acctest.IsUUID(*v):
			e.add("sectionId must be a UUID")
		default:
			id := strings.ToLower(*v)
			if s, ok := state(f).sections[id]; !ok || s.StatusPageID != c.StatusPageID {
				e.add("sectionId: unknown section %s", *v)
			}
			c.SectionID = strPtr(id)
		}
	}
	if v, present := in.boolean("visible", e); present {
		c.Visible = v
	}
	if v, present := in.integer("position", 0, e); present {
		c.Position = v
	}
	if v, present := in.str("status", false, e); present && v != nil {
		if !oneOf(*v, "operational", "degraded", "partial_outage", "major_outage", "maintenance") {
			e.add("status must be one of the following values: operational, degraded, partial_outage, major_outage, maintenance")
		}
		c.Status = *v
	}
	applySource(f, in, c, e)
}

// applySource validates the linked monitor/heartbeat against the
// organization (the uptime domain registers those lookups).
func applySource(f *acctest.FakeAPI, in fields, c *component, e *errs) {
	obj, present := in.object("source", e)
	if !present {
		return
	}
	if obj == nil {
		c.Source = nil
		return
	}
	typ, _ := obj.str("type", false, e)
	id, _ := obj.str("id", false, e)
	switch {
	case typ == nil || !oneOf(*typ, "monitor", "heartbeat"):
		e.add("source.type must be one of the following values: monitor, heartbeat")
	case id == nil || !acctest.IsUUID(*id):
		e.add("source.id must be a UUID")
	default:
		ref := strings.ToLower(*id)
		if _, ok := f.Lookup(*typ, ref); !ok {
			e.add("source.id: unknown %s %s", *typ, *id)
		}
		c.Source = &source{Type: *typ, ID: ref}
	}
}

func createComponent(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	p, ok := findPage(f, w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var e errs
	c := &component{StatusPageID: p.ID, Visible: true, Status: "operational"}
	if !in.present("name") {
		e.add("name must be a string")
	}
	applyComponent(f, in, c, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	c.ID = f.NewID()
	c.CreatedAt = f.Now()
	state(f).components[c.ID] = c
	acctest.WriteJSON(w, http.StatusCreated, componentJSON(c))
}

func updateComponent(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	_, current, ok := findComponent(f, w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r)
	if !ok {
		return
	}
	var e errs
	next := *current
	applyComponent(f, in, &next, &e)
	if len(e) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, e...)
		return
	}
	*current = next
	acctest.WriteJSON(w, http.StatusOK, componentJSON(current))
}

func deleteComponent(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) {
	_, c, ok := findComponent(f, w, r)
	if !ok {
		return
	}
	delete(state(f).components, c.ID)
	acctest.WriteJSON(w, http.StatusNoContent, nil)
}
