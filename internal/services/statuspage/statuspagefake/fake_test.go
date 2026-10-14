package statuspagefake_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage/statuspagefake"
)

const (
	base        = "/v1/uptime/status-pages"
	seededMonID = "00000000-0000-4000-b000-00000000a001"
)

type api struct {
	t *testing.T
	f *acctest.FakeAPI
}

func newAPI(t *testing.T) *api {
	t.Helper()
	f := acctest.NewFakeAPI(t, statuspagefake.Register, func(f *acctest.FakeAPI) {
		f.RegisterLookup("monitor", func(id string) (string, bool) { return "Seeded", id == seededMonID })
	})
	return &api{t: t, f: f}
}

// call sends body (a JSON literal, "" for none) and decodes the answer.
func (a *api) call(method, path, body string) (int, any) {
	a.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, a.f.URL+path, reader)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+a.f.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	var out any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			a.t.Fatalf("%s %s: invalid JSON %s", method, path, raw)
		}
	}
	return resp.StatusCode, out
}

// expect asserts the status code and returns the answer as an object.
func (a *api) expect(want int, method, path, body string) map[string]any {
	a.t.Helper()
	got, out := a.call(method, path, body)
	if got != want {
		a.t.Fatalf("%s %s %s = %d %v, want %d", method, path, body, got, out, want)
	}
	obj, _ := out.(map[string]any)
	return obj
}

func (a *api) createPage(slug, extra string) string {
	a.t.Helper()
	body := `{"name":"Page ` + slug + `","slug":"` + slug + `"` + extra + `}`
	return a.expect(http.StatusCreated, http.MethodPost, base, body)["id"].(string)
}

func TestPages_defaultsAndNulls(t *testing.T) {
	a := newAPI(t)
	page := a.expect(http.StatusCreated, http.MethodPost, base, `{"name":"  Acme  ","slug":"acme","headline":""}`)
	want := map[string]any{
		"name": "Acme", "slug": "acme", "subdomain": nil, "customDomain": nil, "headline": nil,
		"defaultLocale": "en", "isPublic": true, "passwordProtected": false, "theme": "system",
		"hideWatermark": false, "showOverallBanner": true, "showUptimeHistory": true, "showUptimePct": true,
		"showResponseTimes": false, "historyWindow": float64(90), "noindex": false, "announcement": nil,
		"metaTitle": nil, "publicUrl": "https://acme.status.mihari.test",
	}
	for k, v := range want {
		if page[k] != v {
			t.Errorf("%s = %#v, want %#v", k, page[k], v)
		}
	}
	if ips, ok := page["allowedIps"].([]any); !ok || len(ips) != 0 {
		t.Errorf("allowedIps = %#v, want []", page["allowedIps"])
	}
	id := page["id"].(string)
	path := base + "/" + id

	// NOT NULL fields reject null; nullable ones clear.
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"name":null}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"theme":null}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"isPublic":null}`)
	a.expect(http.StatusOK, http.MethodPatch, path, `{"announcement":{"text":"Hi"}}`)
	got := a.expect(http.StatusOK, http.MethodPatch, path, `{"announcement":null,"allowedIps":null}`)
	if got["announcement"] != nil {
		t.Errorf("announcement = %v, want null", got["announcement"])
	}
	// customHead is refused even when null.
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"customHead":null}`)
	// slug: accepted only when unchanged.
	a.expect(http.StatusOK, http.MethodPatch, path, `{"slug":"acme"}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"slug":"other"}`)
	// locales must contain the default locale.
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"locales":["fr"]}`)
	a.expect(http.StatusOK, http.MethodPatch, path, `{"locales":["fr","en"],"defaultLocale":"fr"}`)
	// Upper-case UUIDs address the same page.
	a.expect(http.StatusOK, http.MethodGet, base+"/"+strings.ToUpper(id), "")
	a.expect(http.StatusBadRequest, http.MethodGet, base+"/acme", "")

	a.expect(http.StatusNoContent, http.MethodDelete, path, "")
	a.expect(http.StatusNotFound, http.MethodGet, path, "")
	a.expect(http.StatusNotFound, http.MethodDelete, path, "")
}

func TestPages_globalSlugAndSubdomainUniqueness(t *testing.T) {
	a := newAPI(t)
	first := a.createPage("alpha", `,"subdomain":"alpha-vanity"`)

	a.expect(http.StatusConflict, http.MethodPost, base, `{"name":"x","slug":"alpha"}`)
	a.expect(http.StatusConflict, http.MethodPost, base, `{"name":"x","slug":"alpha-vanity"}`)
	a.expect(http.StatusConflict, http.MethodPost, base, `{"name":"x","slug":"beta","subdomain":"alpha"}`)
	a.expect(http.StatusConflict, http.MethodPost, base, `{"name":"x","slug":"beta","subdomain":"alpha-vanity"}`)
	a.expect(http.StatusBadRequest, http.MethodPost, base, `{"name":"x","slug":"-bad"}`)

	second := a.createPage("beta", `,"subdomain":"beta"`) // its own slug: fine
	a.expect(http.StatusConflict, http.MethodPatch, base+"/"+second, `{"subdomain":"alpha"}`)
	a.expect(http.StatusOK, http.MethodPatch, base+"/"+first, `{"subdomain":null}`)
	a.expect(http.StatusOK, http.MethodPatch, base+"/"+second, `{"subdomain":"alpha-vanity"}`)
}

func TestPages_listFilterAndOrder(t *testing.T) {
	a := newAPI(t)
	a.expect(http.StatusCreated, http.MethodPost, base, `{"name":"Zulu","slug":"zulu"}`)
	a.expect(http.StatusCreated, http.MethodPost, base, `{"name":"Alpha","slug":"alpha"}`)

	_, out := a.call(http.MethodGet, base, "")
	list := out.([]any)
	if len(list) != 2 || list[0].(map[string]any)["name"] != "Alpha" {
		t.Fatalf("list = %v, want Alpha first", list)
	}
	_, out = a.call(http.MethodGet, base+"?slug=zulu", "")
	if list := out.([]any); len(list) != 1 || list[0].(map[string]any)["slug"] != "zulu" {
		t.Fatalf("filtered list = %v", list)
	}
}

func TestPages_password(t *testing.T) {
	a := newAPI(t)
	id := a.createPage("secret", `,"password":"s3cret"`)
	if got, set := statuspagefake.Password(a.f, id); !set || got != "s3cret" {
		t.Fatalf("password = %q, %v", got, set)
	}
	page := a.expect(http.StatusOK, http.MethodPatch, base+"/"+id, `{"password":""}`)
	if page["passwordProtected"] != false {
		t.Fatalf("passwordProtected = %v after clearing", page["passwordProtected"])
	}
	a.expect(http.StatusOK, http.MethodPatch, base+"/"+id, `{"password":"again"}`)
	a.expect(http.StatusOK, http.MethodPatch, base+"/"+id, `{"password":null}`)
	if n := statuspagefake.PasswordWrites(a.f, id); n != 2 {
		t.Fatalf("PasswordWrites = %d, want 2", n)
	}
}

func TestPages_freePlan(t *testing.T) {
	a := newAPI(t)
	statuspagefake.SetFreePlan(a.f, true)
	a.expect(http.StatusForbidden, http.MethodPost, base, `{"name":"x","slug":"x","password":"p"}`)
	a.expect(http.StatusForbidden, http.MethodPost, base, `{"name":"x","slug":"x","allowedIps":["10.0.0.0/8"]}`)
	id := a.createPage("x", "")
	a.expect(http.StatusForbidden, http.MethodPost, base, `{"name":"y","slug":"y"}`)
	a.expect(http.StatusForbidden, http.MethodPatch, base+"/"+id, `{"password":"p"}`)
	// Turning an add-on off is always allowed.
	a.expect(http.StatusOK, http.MethodPatch, base+"/"+id, `{"password":"","allowedIps":[]}`)
}

func TestSections_positions(t *testing.T) {
	a := newAPI(t)
	page := a.createPage("sections", "")
	sections := base + "/" + page + "/sections"

	s0 := a.expect(http.StatusCreated, http.MethodPost, sections, `{"title":" Core "}`)
	s1 := a.expect(http.StatusCreated, http.MethodPost, sections, `{"title":"Edge","collapsible":false}`)
	if s0["position"] != float64(0) || s1["position"] != float64(1) || s0["title"] != "Core" || s1["collapsible"] != false {
		t.Fatalf("appended sections = %v, %v", s0, s1)
	}
	// An explicit position is stored as is; siblings are never renumbered.
	a.expect(http.StatusCreated, http.MethodPost, sections, `{"title":"Top","position":0}`)
	got := a.expect(http.StatusOK, http.MethodGet, sections+"/"+s1["id"].(string), "")
	if got["position"] != float64(1) {
		t.Fatalf("sibling renumbered: %v", got)
	}
	a.expect(http.StatusBadRequest, http.MethodPost, sections, `{"title":""}`)
	a.expect(http.StatusBadRequest, http.MethodPost, sections, `{"collapsible":true}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, sections+"/"+s1["id"].(string), `{"position":-1}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, sections+"/"+s1["id"].(string), `{"title":null}`)

	other := a.createPage("other", "")
	a.expect(http.StatusNotFound, http.MethodGet, base+"/"+other+"/sections/"+s1["id"].(string), "")
}

func TestComponents_references(t *testing.T) {
	a := newAPI(t)
	page := a.createPage("components", "")
	other := a.createPage("elsewhere", "")
	components := base + "/" + page + "/components"
	section := a.expect(http.StatusCreated, http.MethodPost, base+"/"+page+"/sections", `{"title":"Core"}`)["id"].(string)
	foreign := a.expect(http.StatusCreated, http.MethodPost, base+"/"+other+"/sections", `{"title":"Other"}`)["id"].(string)

	c := a.expect(http.StatusCreated, http.MethodPost, components, `{"name":"API","displayName":""}`)
	want := map[string]any{"sectionId": nil, "displayName": nil, "description": nil, "visible": true,
		"position": float64(0), "status": "operational", "source": nil}
	for k, v := range want {
		if c[k] != v {
			t.Errorf("%s = %#v, want %#v", k, c[k], v)
		}
	}
	path := components + "/" + c["id"].(string)

	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"sectionId":"`+foreign+`"}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"source":{"type":"monitor","id":"00000000-0000-4000-b000-00000000ffff"}}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"source":{"type":"incident","id":"`+seededMonID+`"}}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"status":"down"}`)
	a.expect(http.StatusBadRequest, http.MethodPatch, path, `{"visible":null}`)

	got := a.expect(http.StatusOK, http.MethodPatch, path,
		`{"sectionId":"`+strings.ToUpper(section)+`","source":{"type":"monitor","id":"`+strings.ToUpper(seededMonID)+`"}}`)
	src, _ := got["source"].(map[string]any)
	if got["sectionId"] != section || src["id"] != seededMonID || src["type"] != "monitor" {
		t.Fatalf("references not stored lower-case: %v", got)
	}
	got = a.expect(http.StatusOK, http.MethodPatch, path, `{"source":null}`)
	if got["source"] != nil {
		t.Fatalf("source = %v after unlinking", got["source"])
	}

	// Deleting the section un-sections its components.
	a.expect(http.StatusOK, http.MethodPatch, path, `{"sectionId":"`+section+`"}`)
	a.expect(http.StatusNoContent, http.MethodDelete, base+"/"+page+"/sections/"+section, "")
	if got := a.expect(http.StatusOK, http.MethodGet, path, ""); got["sectionId"] != nil {
		t.Fatalf("sectionId = %v after deleting the section", got["sectionId"])
	}

	// Deleting the page deletes its children.
	a.expect(http.StatusNoContent, http.MethodDelete, base+"/"+page, "")
	a.expect(http.StatusNotFound, http.MethodGet, path, "")
}
