package telemetryfake_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry/telemetryfake"
)

const (
	sources = "/v1/telemetry/sources"
	apps    = "/v1/errors/applications"
)

var (
	tokenRE     = regexp.MustCompile(`^mih_ingest_[0-9a-f]{40}$`)
	publicKeyRE = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

type response struct {
	status int
	body   map[string]any
	list   []map[string]any
}

func call(t *testing.T, f *acctest.FakeAPI, method, path, body string) response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, f.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := response{status: resp.StatusCode}
	switch {
	case len(raw) == 0:
	case raw[0] == '[':
		if err := json.Unmarshal(raw, &out.list); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
	default:
		if err := json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
	}
	return out
}

func newFake(t *testing.T) *acctest.FakeAPI {
	t.Helper()
	return acctest.NewFakeAPI(t, telemetryfake.Register)
}

func mustStatus(t *testing.T, resp response, want int) {
	t.Helper()
	if resp.status != want {
		t.Fatalf("status %d, want %d (body %v)", resp.status, want, resp.body)
	}
}

func create(t *testing.T, f *acctest.FakeAPI, base, body string) map[string]any {
	t.Helper()
	resp := call(t, f, http.MethodPost, base, body)
	mustStatus(t, resp, http.StatusCreated)
	return resp.body
}

func stringList(t *testing.T, v any) []string {
	t.Helper()
	items, ok := v.([]any)
	if !ok {
		t.Fatalf("expected a JSON array, got %#v", v)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("expected strings, got %#v", item)
		}
		out = append(out, s)
	}
	return out
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func messages(t *testing.T, resp response) string {
	t.Helper()
	b, err := json.Marshal(resp.body["message"])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateTelemetrySource_defaultsAndShape(t *testing.T) {
	f := newFake(t)
	src := create(t, f, sources, `{"name":"  API logs  "}`)

	if src["name"] != "API logs" || src["slug"] != "api-logs" {
		t.Fatalf("name must be trimmed and the slug derived from it: %v", src)
	}
	if src["environment"] != "production" || src["paused"] != false {
		t.Fatalf("unexpected defaults: %v", src)
	}
	equal(t, "signals", stringList(t, src["signals"]), []string{"logs"})
	equal(t, "protocols", stringList(t, src["protocols"]), []string{"otlp", "vector"})
	for _, key := range []string{"description", "platform", "dsn", "lastEventAt"} {
		if v, ok := src[key]; !ok || v != nil {
			t.Fatalf("%s must be present and null, got %v (present %v)", key, v, ok)
		}
	}
	token, _ := src["ingestToken"].(string)
	if !tokenRE.MatchString(token) {
		t.Fatalf("ingestToken %q is not mih_ingest_ + 40 hex", token)
	}
	if src["tokenPrefix"] != token[:18]+"…" {
		t.Fatalf("tokenPrefix %v must be the first 18 characters of the token + …", src["tokenPrefix"])
	}
	if pk, _ := src["publicKey"].(string); !publicKeyRE.MatchString(pk) {
		t.Fatalf("publicKey %q is not 32 hex", pk)
	}
	for _, key := range []string{"id", "createdAt", "updatedAt"} {
		if s, _ := src[key].(string); s == "" {
			t.Fatalf("%s missing: %v", key, src)
		}
	}

	// GET never returns the token.
	got := call(t, f, http.MethodGet, sources+"/"+src["id"].(string), "")
	mustStatus(t, got, http.StatusOK)
	if _, ok := got.body["ingestToken"]; ok {
		t.Fatalf("GET must not return the ingest token: %v", got.body)
	}
}

func TestTelemetrySignals(t *testing.T) {
	f := newFake(t)
	src := create(t, f, sources, `{"name":"s","signals":["traces","metrics"]}`)
	equal(t, "signals (enum order)", stringList(t, src["signals"]), []string{"metrics", "traces"})
	equal(t, "protocols", stringList(t, src["protocols"]), []string{"otlp", "prometheus"})

	src = create(t, f, sources, `{"name":"s","signals":["traces","logs","metrics"]}`)
	equal(t, "signals", stringList(t, src["signals"]), []string{"logs", "metrics", "traces"})
	equal(t, "protocols", stringList(t, src["protocols"]), []string{"otlp", "vector", "prometheus"})

	for _, body := range []string{
		`{"name":"s","signals":["errors"]}`,
		`{"name":"s","signals":["logs","errors"]}`,
		`{"name":"s","signals":[]}`,
		`{"name":"s","signals":null}`,
		`{"name":"s","signals":["logs","logs"]}`,
		`{"name":"s","signals":["spans"]}`,
		`{"name":"s","signals":"logs"}`,
	} {
		resp := call(t, f, http.MethodPost, sources, body)
		mustStatus(t, resp, http.StatusBadRequest)
		if _, ok := resp.body["message"].([]any); !ok {
			t.Fatalf("%s: a 400 carries a message array, got %v", body, resp.body)
		}
	}

	// PATCH recomputes the protocols.
	id := src["id"].(string)
	patched := call(t, f, http.MethodPatch, sources+"/"+id, `{"signals":["traces"]}`)
	mustStatus(t, patched, http.StatusOK)
	equal(t, "protocols after PATCH", stringList(t, patched.body["protocols"]), []string{"otlp"})
	mustStatus(t, call(t, f, http.MethodPatch, sources+"/"+id, `{"signals":["errors"]}`), http.StatusBadRequest)
}

func TestPatchSemantics(t *testing.T) {
	f := newFake(t)
	src := create(t, f, sources, `{"name":"api","description":"pods","environment":"staging","paused":true}`)
	id := src["id"].(string)
	if src["paused"] != true || src["description"] != "pods" || src["environment"] != "staging" {
		t.Fatalf("create must apply every field: %v", src)
	}

	// Absent keys are unchanged; the slug survives a rename.
	resp := call(t, f, http.MethodPatch, sources+"/"+id, `{"name":"renamed"}`)
	mustStatus(t, resp, http.StatusOK)
	if resp.body["name"] != "renamed" || resp.body["slug"] != "api" || resp.body["description"] != "pods" ||
		resp.body["environment"] != "staging" || resp.body["paused"] != true {
		t.Fatalf("unexpected PATCH result: %v", resp.body)
	}
	if _, ok := resp.body["ingestToken"]; ok {
		t.Fatalf("PATCH must not return the token")
	}

	// null clears the nullable description; blank is stored as null.
	resp = call(t, f, http.MethodPatch, sources+"/"+id, `{"description":null,"paused":false}`)
	mustStatus(t, resp, http.StatusOK)
	if resp.body["description"] != nil || resp.body["paused"] != false {
		t.Fatalf("description must be cleared and the source resumed: %v", resp.body)
	}
	resp = call(t, f, http.MethodPatch, sources+"/"+id, `{"description":"  "}`)
	mustStatus(t, resp, http.StatusOK)
	if resp.body["description"] != nil {
		t.Fatalf("a blank description must be stored as null: %v", resp.body)
	}

	// null on NOT NULL fields, blank names/environments and keys of the
	// other kind are 400s.
	for _, body := range []string{
		`{"name":null}`, `{"name":"   "}`, `{"environment":null}`, `{"environment":" "}`,
		`{"paused":null}`, `{"paused":"true"}`, `{"platform":"go"}`, `{"retentionDays":30}`,
	} {
		resp := call(t, f, http.MethodPatch, sources+"/"+id, body)
		mustStatus(t, resp, http.StatusBadRequest)
		if msgs := messages(t, resp); !strings.HasPrefix(msgs, `["`) {
			t.Fatalf("%s: a 400 carries a non-empty message array, got %s", body, msgs)
		}
	}
}

func TestErrorApplication(t *testing.T) {
	f := newFake(t)
	app := create(t, f, apps, `{"name":"web","platform":"browser"}`)
	equal(t, "signals", stringList(t, app["signals"]), []string{"errors"})
	equal(t, "protocols", stringList(t, app["protocols"]), []string{"sentry"})
	if app["platform"] != "browser" {
		t.Fatalf("platform: %v", app)
	}
	dsn, _ := app["dsn"].(string)
	pk, _ := app["publicKey"].(string)
	if !strings.HasPrefix(dsn, "https://"+pk+"@") || !strings.Contains(dsn, "/v1/ingest/sentry/") {
		t.Fatalf("dsn %q must embed the public key %q", dsn, pk)
	}

	for _, body := range []string{
		`{"name":"web"}`,
		`{"name":"web","platform":"cobol"}`,
		`{"name":"web","platform":null}`,
		`{"name":"web","platform":"go","signals":["errors"]}`,
	} {
		mustStatus(t, call(t, f, http.MethodPost, apps, body), http.StatusBadRequest)
	}

	id := app["id"].(string)
	resp := call(t, f, http.MethodPatch, apps+"/"+id, `{"platform":"python","paused":true}`)
	mustStatus(t, resp, http.StatusOK)
	if resp.body["platform"] != "python" || resp.body["paused"] != true || resp.body["dsn"] != dsn {
		t.Fatalf("unexpected PATCH result: %v", resp.body)
	}
	mustStatus(t, call(t, f, http.MethodPatch, apps+"/"+id, `{"platform":null}`), http.StatusBadRequest)
	mustStatus(t, call(t, f, http.MethodPatch, apps+"/"+id, `{"signals":["errors"]}`), http.StatusBadRequest)
}

func TestRotateToken(t *testing.T) {
	f := newFake(t)
	for _, c := range []struct{ base, body string }{
		{sources, `{"name":"s"}`},
		{apps, `{"name":"a","platform":"go"}`},
	} {
		created := create(t, f, c.base, c.body)
		id := created["id"].(string)
		resp := call(t, f, http.MethodPost, c.base+"/"+id+"/rotate-token", "")
		mustStatus(t, resp, http.StatusOK)
		token, _ := resp.body["ingestToken"].(string)
		if !tokenRE.MatchString(token) || token == created["ingestToken"] {
			t.Fatalf("%s: rotation must mint a new token, got %q", c.base, token)
		}
		if resp.body["tokenPrefix"] != token[:18]+"…" {
			t.Fatalf("%s: tokenPrefix must follow the new token", c.base)
		}
		if resp.body["publicKey"] != created["publicKey"] || resp.body["dsn"] != created["dsn"] {
			t.Fatalf("%s: the public key and DSN never change on rotation", c.base)
		}
	}
}

func TestKindSeparation(t *testing.T) {
	f := newFake(t)
	src := create(t, f, sources, `{"name":"shared"}`)
	app := create(t, f, apps, `{"name":"shared","platform":"node"}`)

	for _, c := range []struct{ base, foreignID string }{
		{sources, app["id"].(string)},
		{apps, src["id"].(string)},
	} {
		mustStatus(t, call(t, f, http.MethodGet, c.base+"/"+c.foreignID, ""), http.StatusNotFound)
		mustStatus(t, call(t, f, http.MethodPatch, c.base+"/"+c.foreignID, `{"name":"x"}`), http.StatusNotFound)
		mustStatus(t, call(t, f, http.MethodPost, c.base+"/"+c.foreignID+"/rotate-token", ""), http.StatusNotFound)
		mustStatus(t, call(t, f, http.MethodDelete, c.base+"/"+c.foreignID, ""), http.StatusNotFound)
	}

	list := call(t, f, http.MethodGet, sources+"?name=shared", "")
	mustStatus(t, list, http.StatusOK)
	if len(list.list) != 1 || list.list[0]["id"] != src["id"] {
		t.Fatalf("the telemetry list must not contain applications: %v", list.list)
	}
	list = call(t, f, http.MethodGet, apps, "")
	if len(list.list) != 1 || list.list[0]["id"] != app["id"] {
		t.Fatalf("the application list must not contain telemetry sources: %v", list.list)
	}
	if _, ok := list.list[0]["ingestToken"]; ok {
		t.Fatalf("lists never carry the token")
	}

	// Both kinds answer the "data_source" lookup other domains use.
	f.Do(func() {
		for _, id := range []string{src["id"].(string), app["id"].(string)} {
			if name, ok := f.Lookup(telemetryfake.LookupKind, id); !ok || name != "shared" {
				t.Errorf("lookup %s = %q, %v", id, name, ok)
			}
		}
		if _, ok := f.Lookup(telemetryfake.LookupKind, "00000000-0000-4000-8000-999999999999"); ok {
			t.Errorf("an unknown id must not resolve")
		}
	})
}

func TestListNameFilterIsExact(t *testing.T) {
	f := newFake(t)
	create(t, f, sources, `{"name":"api"}`)
	create(t, f, sources, `{"name":"api-extra"}`)
	create(t, f, sources, `{"name":"api"}`)
	list := call(t, f, http.MethodGet, sources+"?name=api", "")
	mustStatus(t, list, http.StatusOK)
	if len(list.list) != 2 {
		t.Fatalf("exact name filter: got %d sources", len(list.list))
	}
	if all := call(t, f, http.MethodGet, sources, ""); len(all.list) != 3 {
		t.Fatalf("unfiltered list: got %d sources", len(all.list))
	}
}

func TestDeleteAndMalformedIDs(t *testing.T) {
	f := newFake(t)
	src := create(t, f, sources, `{"name":"gone"}`)
	id := src["id"].(string)
	mustStatus(t, call(t, f, http.MethodDelete, sources+"/"+id, ""), http.StatusNoContent)
	mustStatus(t, call(t, f, http.MethodGet, sources+"/"+id, ""), http.StatusNotFound)
	mustStatus(t, call(t, f, http.MethodDelete, sources+"/"+id, ""), http.StatusNotFound)
	mustStatus(t, call(t, f, http.MethodGet, sources+"/not-a-uuid", ""), http.StatusBadRequest)
	mustStatus(t, call(t, f, http.MethodGet, apps+"/not-a-uuid", ""), http.StatusBadRequest)
}
