package statuspage_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
)

type recorded struct {
	method string
	path   string
	query  string
	body   map[string]any
}

// apiServer answers every request with status/response and records it.
func apiServer(t *testing.T, status int, response string) (*client.Client, *[]recorded) {
	t.Helper()
	var calls []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading body: %v", err)
		}
		rec := recorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.body); err != nil {
				t.Errorf("request body is not a JSON object: %s", raw)
			}
		}
		calls = append(calls, rec)
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing bearer token")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}

const pageJSON = `{
  "id":"11111111-1111-4111-8111-111111111111","name":"Acme","slug":"acme","subdomain":null,
  "customDomain":"status.acme.com","publicUrl":"https://status.acme.com","headline":"Hi","websiteUrl":null,
  "defaultLocale":"en","locales":["en","fr"],"brandColor":"#4f46e5","brandColorTo":null,"isPublic":true,
  "passwordProtected":true,"allowedIps":["10.0.0.0/8"],"theme":"dark","customCss":null,"hideWatermark":false,
  "showOverallBanner":true,"showUptimeHistory":true,"showUptimePct":false,"showResponseTimes":true,
  "historyWindow":30,"noindex":true,"announcement":{"enabled":true,"text":"Migration","level":"warning"},
  "metaTitle":null,"metaDescription":"desc","createdAt":"2026-10-02T09:00:00.000Z","updatedAt":"2026-10-02T09:00:01.000Z"
}`

func TestCreateStatusPage_wire(t *testing.T) {
	c, calls := apiServer(t, http.StatusCreated, pageJSON)
	page, err := statuspage.CreateStatusPage(context.Background(), c, statuspage.StatusPageRequest{
		Name:         client.Value("Acme"),
		Slug:         client.Value("acme"),
		Subdomain:    client.Null[string](),
		IsPublic:     client.Value(false),
		Locales:      client.Value([]string{"en", "fr"}),
		Announcement: client.Value(statuspage.Announcement{Enabled: true, Text: "Migration", Level: "warning"}),
		Password:     client.Value("s3cret"),
		AllowedIPs:   client.Value([]string{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.method != http.MethodPost || got.path != "/v1/uptime/status-pages" {
		t.Fatalf("call = %s %s", got.method, got.path)
	}
	want := map[string]any{
		"name": "Acme", "slug": "acme", "subdomain": nil, "isPublic": false,
		"locales":      []any{"en", "fr"},
		"announcement": map[string]any{"enabled": true, "text": "Migration", "level": "warning"},
		"password":     "s3cret",
		"allowedIps":   []any{},
	}
	if !reflect.DeepEqual(got.body, want) {
		t.Fatalf("body = %#v\nwant %#v", got.body, want)
	}

	if page.ID != "11111111-1111-4111-8111-111111111111" || page.Slug != "acme" || page.HistoryWindow != 30 {
		t.Fatalf("decoded page = %+v", page)
	}
	if page.Subdomain != nil || page.CustomDomain == nil || *page.CustomDomain != "status.acme.com" {
		t.Fatalf("nullable strings decoded wrong: %+v", page)
	}
	if page.Announcement == nil || page.Announcement.Level != "warning" || !page.Announcement.Enabled {
		t.Fatalf("announcement = %+v", page.Announcement)
	}
	if !reflect.DeepEqual(page.AllowedIPs, []string{"10.0.0.0/8"}) || !reflect.DeepEqual(page.Locales, []string{"en", "fr"}) {
		t.Fatalf("arrays decoded wrong: %+v", page)
	}
	if !page.PasswordProtected || !page.Noindex || !page.ShowResponseTimes || page.ShowUptimePct {
		t.Fatalf("booleans decoded wrong: %+v", page)
	}
}

func TestUpdateStatusPage_sendsNullsAndOmitsUnset(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, pageJSON)
	_, err := statuspage.UpdateStatusPage(context.Background(), c, "11111111-1111-4111-8111-111111111111", statuspage.StatusPageRequest{
		Name:         client.Value("Acme"),
		Headline:     client.Null[string](),
		Announcement: client.Null[statuspage.Announcement](),
		Password:     client.Value(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.method != http.MethodPatch || got.path != "/v1/uptime/status-pages/11111111-1111-4111-8111-111111111111" {
		t.Fatalf("call = %s %s", got.method, got.path)
	}
	want := map[string]any{"name": "Acme", "headline": nil, "announcement": nil, "password": ""}
	if !reflect.DeepEqual(got.body, want) {
		t.Fatalf("body = %#v\nwant %#v", got.body, want)
	}
}

func TestListStatusPages_slugFilter(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, "["+pageJSON+"]")
	pages, err := statuspage.ListStatusPages(context.Background(), c, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || (*calls)[0].query != "slug=acme" || (*calls)[0].path != "/v1/uptime/status-pages" {
		t.Fatalf("pages=%d call=%+v", len(pages), (*calls)[0])
	}

	_, err = statuspage.ListStatusPages(context.Background(), c, "")
	if err != nil {
		t.Fatal(err)
	}
	if (*calls)[1].query != "" {
		t.Fatalf("unfiltered list sent query %q", (*calls)[1].query)
	}
}

func TestGetStatusPage_notFound(t *testing.T) {
	c, _ := apiServer(t, http.StatusNotFound, `{"statusCode":404,"message":"Status page not found","error":"Not Found"}`)
	_, err := statuspage.GetStatusPage(context.Background(), c, "11111111-1111-4111-8111-111111111111")
	if !client.IsNotFound(err) {
		t.Fatalf("err = %v, want a 404", err)
	}
	if err := statuspage.DeleteStatusPage(context.Background(), c, "11111111-1111-4111-8111-111111111111"); !client.IsNotFound(err) {
		t.Fatalf("delete err = %v, want a 404", err)
	}
}

func TestSectionCalls_wire(t *testing.T) {
	const section = `{"id":"s1","statusPageId":"p1","title":"Core","collapsible":false,"position":3,"createdAt":"2026-10-02T09:00:00.000Z"}`
	c, calls := apiServer(t, http.StatusCreated, section)
	ctx := context.Background()

	got, err := statuspage.CreateSection(ctx, c, "p1", statuspage.SectionRequest{
		Title: client.Value("Core"), Collapsible: client.Value(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Position != 3 || got.Collapsible || got.StatusPageID != "p1" {
		t.Fatalf("decoded section = %+v", got)
	}
	if _, err := statuspage.UpdateSection(ctx, c, "p1", "s1", statuspage.SectionRequest{Position: client.Value(int64(0))}); err != nil {
		t.Fatal(err)
	}
	if _, err := statuspage.GetSection(ctx, c, "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := statuspage.DeleteSection(ctx, c, "p1", "s1"); err != nil {
		t.Fatal(err)
	}

	want := []recorded{
		{method: http.MethodPost, path: "/v1/uptime/status-pages/p1/sections", body: map[string]any{"title": "Core", "collapsible": false}},
		// position 0 is a value, not "unset".
		{method: http.MethodPatch, path: "/v1/uptime/status-pages/p1/sections/s1", body: map[string]any{"position": float64(0)}},
		{method: http.MethodGet, path: "/v1/uptime/status-pages/p1/sections/s1"},
		{method: http.MethodDelete, path: "/v1/uptime/status-pages/p1/sections/s1"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls = %#v\nwant %#v", *calls, want)
	}
}

func TestComponentCalls_wire(t *testing.T) {
	const component = `{"id":"c1","statusPageId":"p1","sectionId":null,"name":"API","displayName":null,
		"description":"Public API","visible":true,"position":0,"status":"degraded",
		"source":{"type":"heartbeat","id":"h1"},"createdAt":"2026-10-02T09:00:00.000Z"}`
	c, calls := apiServer(t, http.StatusOK, component)
	ctx := context.Background()

	got, err := statuspage.CreateComponent(ctx, c, "p1", statuspage.ComponentRequest{
		Name:      client.Value("API"),
		SectionID: client.Null[string](),
		Source:    client.Value(statuspage.ComponentSource{Type: statuspage.SourceMonitor, ID: "m1"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Source == nil || got.Source.Type != "heartbeat" || got.SectionID != nil || got.Status != "degraded" {
		t.Fatalf("decoded component = %+v", got)
	}
	if _, err := statuspage.UpdateComponent(ctx, c, "p1", "c1", statuspage.ComponentRequest{
		Source: client.Null[statuspage.ComponentSource](), DisplayName: client.Null[string](),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := statuspage.ListComponents(ctx, c, "p1"); err == nil {
		t.Fatal("decoding an object as a list should fail")
	}
	if err := statuspage.DeleteComponent(ctx, c, "p1", "c1"); err != nil {
		t.Fatal(err)
	}

	want := []recorded{
		{method: http.MethodPost, path: "/v1/uptime/status-pages/p1/components", body: map[string]any{
			"name": "API", "sectionId": nil, "source": map[string]any{"type": "monitor", "id": "m1"},
		}},
		{method: http.MethodPatch, path: "/v1/uptime/status-pages/p1/components/c1", body: map[string]any{
			"source": nil, "displayName": nil,
		}},
		{method: http.MethodGet, path: "/v1/uptime/status-pages/p1/components"},
		{method: http.MethodDelete, path: "/v1/uptime/status-pages/p1/components/c1"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls = %#v\nwant %#v", *calls, want)
	}
}

func TestListSections_emptyArray(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, `[]`)
	sections, err := statuspage.ListSections(context.Background(), c, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 0 || (*calls)[0].path != "/v1/uptime/status-pages/p1/sections" {
		t.Fatalf("sections=%v call=%+v", sections, (*calls)[0])
	}
}

func TestAPIError_conflict(t *testing.T) {
	c, _ := apiServer(t, http.StatusConflict, `{"statusCode":409,"message":"slug \"acme\" is already in use","error":"Conflict"}`)
	_, err := statuspage.CreateStatusPage(context.Background(), c, statuspage.StatusPageRequest{Name: client.Value("x")})
	if !client.IsConflict(err) {
		t.Fatalf("err = %v, want a 409", err)
	}
}
