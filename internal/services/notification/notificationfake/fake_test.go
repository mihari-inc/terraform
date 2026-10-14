package notificationfake_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification/notificationfake"
)

const slackHook = "https://hooks.slack.com/services/T000/B000/abc"

type rawResponse struct {
	status int
	body   map[string]any
	list   []map[string]any
}

func call(t *testing.T, f *acctest.FakeAPI, method, path, body string) rawResponse {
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
	out := rawResponse{status: resp.StatusCode}
	if len(raw) > 0 && raw[0] == '[' {
		if err := json.Unmarshal(raw, &out.list); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
	} else if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
	}
	return out
}

func newFake(t *testing.T) *acctest.FakeAPI {
	return acctest.NewFakeAPI(t, notificationfake.Register)
}

func create(t *testing.T, f *acctest.FakeAPI, body string) map[string]any {
	t.Helper()
	resp := call(t, f, http.MethodPost, "/v1/notification-channels", body)
	if resp.status != http.StatusCreated {
		t.Fatalf("create: status %d, body %v", resp.status, resp.body)
	}
	return resp.body
}

func messages(t *testing.T, resp rawResponse) string {
	t.Helper()
	b, err := json.Marshal(resp.body["message"])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateDefaultsAndShape(t *testing.T) {
	f := newFake(t)
	ch := create(t, f, `{"name":"  ops  ","type":"slack","config":{"webhookUrl":"`+slackHook+`"}}`)
	if ch["name"] != "ops" {
		t.Errorf("name not trimmed: %v", ch["name"])
	}
	if ch["enabled"] != true {
		t.Errorf("enabled default = %v", ch["enabled"])
	}
	cfg, _ := ch["config"].(map[string]any)
	if len(cfg) != 1 || cfg["webhookUrl"] != slackHook {
		t.Errorf("config = %v", ch["config"])
	}
	for _, k := range []string{"id", "createdAt", "updatedAt", "type"} {
		if ch[k] == nil || ch[k] == "" {
			t.Errorf("%s missing in %v", k, ch)
		}
	}
	if name, ok := f.Lookup(notificationfake.LookupKind, ch["id"].(string)); !ok || name != "ops" {
		t.Errorf("lookup = %q, %v", name, ok)
	}
}

// The API counts the name in characters, not bytes: 255 accented characters
// (510 bytes) are a valid name.
func TestCreateNameCountsCharacters(t *testing.T) {
	f := newFake(t)
	name := strings.Repeat("é", 255)
	resp := call(t, f, http.MethodPost, "/v1/notification-channels",
		`{"name":"`+name+`","type":"email","config":{"to":"a@example.com"}}`)
	if resp.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%v)", resp.status, resp.body)
	}
}

func TestCreateValidation(t *testing.T) {
	cases := map[string]struct {
		body string
		want string
	}{
		"missing name":          {`{"type":"email","config":{"to":"a@example.com"}}`, "name must be a string"},
		"blank name":            {`{"name":"   ","type":"email","config":{"to":"a@example.com"}}`, "between 1 and 255"},
		"256 characters":        {`{"name":"` + strings.Repeat("é", 256) + `","type":"email","config":{"to":"a@example.com"}}`, "between 1 and 255"},
		"unknown type":          {`{"name":"x","type":"teams","config":{}}`, "type must be one of"},
		"missing config":        {`{"name":"x","type":"email"}`, "config must be an object"},
		"bad email":             {`{"name":"x","type":"email","config":{"to":"nope"}}`, "config.to must be an email"},
		"key of another type":   {`{"name":"x","type":"email","config":{"url":"https://example.com"}}`, "config.url is not allowed"},
		"extra key":             {`{"name":"x","type":"email","config":{"to":"a@example.com","url":"https://example.com"}}`, "config.url is not allowed"},
		"missing key":           {`{"name":"x","type":"slack","config":{}}`, "config.webhookUrl is required"},
		"null value":            {`{"name":"x","type":"webhook","config":{"url":null}}`, "config.url must be a string"},
		"http":                  {`{"name":"x","type":"webhook","config":{"url":"http://example.com/hook"}}`, "must use HTTPS"},
		"credentials":           {`{"name":"x","type":"webhook","config":{"url":"https://u:p@example.com/hook"}}`, "must not embed credentials"},
		"localhost":             {`{"name":"x","type":"webhook","config":{"url":"https://localhost/hook"}}`, "private address"},
		"loopback":              {`{"name":"x","type":"webhook","config":{"url":"https://127.0.0.1/hook"}}`, "public address"},
		"rfc1918 10/8":          {`{"name":"x","type":"slack","config":{"webhookUrl":"https://10.1.2.3/hook"}}`, "public address"},
		"rfc1918 192.168/16":    {`{"name":"x","type":"webhook","config":{"url":"https://192.168.1.10/hook"}}`, "public address"},
		"rfc1918 172.16/12":     {`{"name":"x","type":"webhook","config":{"url":"https://172.20.0.1/hook"}}`, "public address"},
		"metadata":              {`{"name":"x","type":"webhook","config":{"url":"https://169.254.169.254/latest"}}`, "public address"},
		"ipv6 loopback":         {`{"name":"x","type":"webhook","config":{"url":"https://[::1]/hook"}}`, "public address"},
		"ipv4-mapped loopback":  {`{"name":"x","type":"webhook","config":{"url":"https://[::ffff:127.0.0.1]/hook"}}`, "public address"},
		"single label host":     {`{"name":"x","type":"webhook","config":{"url":"https://intranet/hook"}}`, "could not be resolved"},
		"unknown top-level key": {`{"name":"x","type":"email","config":{"to":"a@example.com"},"webhook_url":"x"}`, "property webhook_url should not exist"},
		"null enabled":          {`{"name":"x","type":"email","enabled":null,"config":{"to":"a@example.com"}}`, "enabled must be a boolean"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			resp := call(t, f, http.MethodPost, "/v1/notification-channels", tc.body)
			if resp.status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%v)", resp.status, resp.body)
			}
			if got := messages(t, resp); !strings.Contains(got, tc.want) {
				t.Fatalf("message %s does not mention %q", got, tc.want)
			}
		})
	}
}

func TestCreateAcceptsPublicIP(t *testing.T) {
	f := newFake(t)
	create(t, f, `{"name":"x","type":"webhook","config":{"url":"https://8.8.8.8/hook"}}`)
}

func TestPatchSemantics(t *testing.T) {
	f := newFake(t)
	ch := create(t, f, `{"name":"a","type":"webhook","enabled":false,"config":{"url":"https://example.com/one"}}`)
	path := "/v1/notification-channels/" + ch["id"].(string)

	// Absent keys are unchanged.
	resp := call(t, f, http.MethodPatch, path, `{"name":"b"}`)
	if resp.status != http.StatusOK || resp.body["name"] != "b" || resp.body["enabled"] != false {
		t.Fatalf("partial patch: %d %v", resp.status, resp.body)
	}
	if resp.body["updatedAt"] == ch["updatedAt"] {
		t.Errorf("updatedAt did not move")
	}

	// Config is replaced wholesale and validated against the stored type.
	resp = call(t, f, http.MethodPatch, path, `{"config":{"url":"https://example.com/two"}}`)
	cfg, _ := resp.body["config"].(map[string]any)
	if resp.status != http.StatusOK || cfg["url"] != "https://example.com/two" {
		t.Fatalf("config patch: %d %v", resp.status, resp.body)
	}

	// Same type is accepted; another type is not.
	if resp := call(t, f, http.MethodPatch, path, `{"type":"webhook"}`); resp.status != http.StatusOK {
		t.Fatalf("same type: %d %v", resp.status, resp.body)
	}
	bad := map[string]string{
		`{"type":"slack","config":{"webhookUrl":"` + slackHook + `"}}`: "type cannot be changed",
		`{"config":{"webhookUrl":"` + slackHook + `"}}`:                "config.webhookUrl is not allowed",
		`{"name":null}`:                         "name should not be null",
		`{"enabled":null}`:                      "enabled must be a boolean",
		`{"config":null}`:                       "config should not be null",
		`{"config":{"url":"http://x.example"}}`: "must use HTTPS",
	}
	for body, want := range bad {
		resp := call(t, f, http.MethodPatch, path, body)
		if resp.status != http.StatusBadRequest || !strings.Contains(messages(t, resp), want) {
			t.Errorf("PATCH %s: %d %v, want 400 %q", body, resp.status, resp.body, want)
		}
	}

	// A rejected PATCH changes nothing.
	got := call(t, f, http.MethodGet, path, "")
	if got.body["type"] != "webhook" || got.body["name"] != "b" {
		t.Fatalf("state changed by a rejected PATCH: %v", got.body)
	}
}

func TestListFilterAndOrder(t *testing.T) {
	f := newFake(t)
	create(t, f, `{"name":"zeta","type":"email","config":{"to":"z@example.com"}}`)
	create(t, f, `{"name":"alpha","type":"email","config":{"to":"a@example.com"}}`)
	create(t, f, `{"name":"alpha","type":"email","config":{"to":"b@example.com"}}`)

	all := call(t, f, http.MethodGet, "/v1/notification-channels", "")
	if len(all.list) != 3 || all.list[0]["name"] != "alpha" || all.list[2]["name"] != "zeta" {
		t.Fatalf("list = %v", all.list)
	}
	if got := call(t, f, http.MethodGet, "/v1/notification-channels?name=alpha", ""); len(got.list) != 2 {
		t.Fatalf("?name=alpha = %v", got.list)
	}
	if got := call(t, f, http.MethodGet, "/v1/notification-channels?name=alp", ""); len(got.list) != 0 {
		t.Fatalf("?name= must be exact, got %v", got.list)
	}
	empty := newFake(t)
	if got := call(t, empty, http.MethodGet, "/v1/notification-channels", ""); got.list == nil || len(got.list) != 0 {
		t.Fatalf("empty list must be [], got %v", got)
	}
}

func TestGetDeleteNotFound(t *testing.T) {
	f := newFake(t)
	ch := create(t, f, `{"name":"x","type":"email","config":{"to":"a@example.com"}}`)
	path := "/v1/notification-channels/" + ch["id"].(string)

	if resp := call(t, f, http.MethodGet, "/v1/notification-channels/not-a-uuid", ""); resp.status != http.StatusBadRequest {
		t.Fatalf("non-uuid: %d", resp.status)
	}
	if resp := call(t, f, http.MethodDelete, path, ""); resp.status != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.status)
	}
	if _, ok := f.Lookup(notificationfake.LookupKind, ch["id"].(string)); ok {
		t.Fatal("lookup still resolves a deleted channel")
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if resp := call(t, f, method, path, ""); resp.status != http.StatusNotFound {
			t.Errorf("%s after delete: %d", method, resp.status)
		}
	}
	if resp := call(t, f, http.MethodPatch, path, `{"name":"y"}`); resp.status != http.StatusNotFound {
		t.Errorf("PATCH after delete: %d", resp.status)
	}
}
