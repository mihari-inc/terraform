package uptimefake_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime/uptimefake"
)

const policyID = "00000000-0000-4000-b000-00000000000a"

type obj = map[string]any

func newFake(t *testing.T) *acctest.FakeAPI {
	t.Helper()
	f := acctest.NewFakeAPI(t, uptimefake.Register)
	f.Do(func() {
		f.RegisterLookup("escalation_policy", func(id string) (string, bool) { return "Primary", id == policyID })
	})
	return f
}

// call sends method path body and decodes the JSON answer (nil for 204).
func call(t *testing.T, f *acctest.FakeAPI, method, path string, body any) (int, obj) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, f.URL+path, &payload)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, nil
	}
	var out any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: decoding: %v", method, path, err)
	}
	if m, ok := out.(obj); ok {
		return resp.StatusCode, m
	}
	return resp.StatusCode, obj{"items": out}
}

func expectStatus(t *testing.T, got, want int, body obj) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %d, want %d (%v)", got, want, body)
	}
}

func expectMessage(t *testing.T, body obj, fragment string) {
	t.Helper()
	raw, _ := json.Marshal(body["message"])
	if !strings.Contains(string(raw), fragment) {
		t.Fatalf("message = %s, want it to mention %q", raw, fragment)
	}
}

func TestMonitorDefaults(t *testing.T) {
	f := newFake(t)
	status, m := call(t, f, http.MethodPost, "/v1/uptime/monitors", obj{"name": "API", "type": "http", "target": "https://x"})
	expectStatus(t, status, http.StatusCreated, m)

	cfg := m["config"].(obj)
	for key, want := range map[string]any{
		"intervalSeconds": 60.0, "status": "up", "paused": false, "method": nil, "statusCode": 200.0,
		"escalationPolicyId": nil, "team": nil,
	} {
		if m[key] != want {
			t.Errorf("%s = %v, want %v", key, m[key], want)
		}
	}
	for key, want := range map[string]any{
		"timeoutMs": 10000.0, "retries": 2.0, "degradedThresholdMs": 1000.0, "followRedirects": true, "verifySsl": true,
		"expectedStatusCode": 200.0, "keyword": nil, "dnsExpectedValue": nil, "githubRepo": nil,
	} {
		if cfg[key] != want {
			t.Errorf("config.%s = %v, want %v", key, cfg[key], want)
		}
	}
	if regions, _ := json.Marshal(m["regions"]); string(regions) != `["EU-WEST-1"]` {
		t.Errorf("regions = %s", regions)
	}
	for _, key := range []string{"tags", "createdAt", "updatedAt"} {
		if m[key] == nil {
			t.Errorf("%s missing", key)
		}
	}
	if ids, _ := json.Marshal(cfg["dataSourceIds"]); string(ids) != `[]` {
		t.Errorf("config.dataSourceIds = %s", ids)
	}
	if headers, _ := json.Marshal(cfg["requestHeaders"]); string(headers) != `[]` {
		t.Errorf("config.requestHeaders = %s", headers)
	}

	_, list := call(t, f, http.MethodGet, "/v1/uptime/monitors", nil)
	items := list["items"].([]any)
	if len(items) != 1 || items[0].(obj)["config"] != nil {
		t.Fatalf("list = %v: summaries carry no config", items)
	}
	if name, ok := f.Lookup("monitor", m["id"].(string)); !ok || name != "API" {
		t.Fatalf("monitor lookup = %q, %v", name, ok)
	}
}

func TestMonitorValidation(t *testing.T) {
	f := newFake(t)
	base := func(extra obj) obj {
		body := obj{"name": "API", "type": "http", "target": "https://x"}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	for _, tc := range []struct {
		body     obj
		fragment string
	}{
		{base(obj{"regions": []string{"US-EAST-1"}}), "unknown or disabled region US-EAST-1"},
		{base(obj{"regions": []string{"NOWHERE-1"}}), "unknown or disabled region NOWHERE-1"},
		{base(obj{"escalationPolicyId": "00000000-0000-4000-8000-0000000000ff"}), "unknown escalation policy"},
		{base(obj{"dataSourceIds": []string{"00000000-0000-4000-8000-0000000000ff"}}), "unknown data source"},
		{base(obj{"repoPath": "/srv/app"}), "repoPath cannot be set through the API"},
		{base(obj{"repoPath": nil}), "repoPath cannot be set through the API"},
		{base(obj{"intervalSeconds": 20}), "intervalSeconds"},
		{base(obj{"type": "smtp"}), "type must be one of"},
		{obj{"type": "http", "target": "https://x"}, "name should not be empty"},
	} {
		status, body := call(t, f, http.MethodPost, "/v1/uptime/monitors", tc.body)
		expectStatus(t, status, http.StatusBadRequest, body)
		expectMessage(t, body, tc.fragment)
	}
}

func TestMonitorPatchSemantics(t *testing.T) {
	f := newFake(t)
	_, m := call(t, f, http.MethodPost, "/v1/uptime/monitors", obj{
		"name": "API", "type": "http", "target": "https://x", "team": "core", "paused": true,
		"escalationPolicyId": policyID,
	})
	if m["paused"] != true || m["status"] != "paused" || m["escalationPolicyId"] != policyID {
		t.Fatalf("created = %v", m)
	}
	path := "/v1/uptime/monitors/" + m["id"].(string)

	// Absent = unchanged, null = cleared, "" = null.
	status, m := call(t, f, http.MethodPatch, path, obj{"team": nil, "keyword": "", "paused": false})
	expectStatus(t, status, http.StatusOK, m)
	if m["team"] != nil || m["config"].(obj)["keyword"] != nil || m["name"] != "API" || m["paused"] != false || m["status"] != "up" {
		t.Fatalf("patched = %v", m)
	}
	for _, field := range []string{"name", "timeoutMs", "tags", "paused", "intervalSeconds", "requestHeaders"} {
		status, body := call(t, f, http.MethodPatch, path, obj{field: nil})
		expectStatus(t, status, http.StatusBadRequest, body)
	}

	expectStatusOf := func(method, p string, want int) {
		t.Helper()
		status, body := call(t, f, method, p, nil)
		expectStatus(t, status, want, body)
	}
	expectStatusOf(http.MethodGet, "/v1/uptime/monitors/not-a-uuid", http.StatusBadRequest)
	expectStatusOf(http.MethodDelete, path, http.StatusNoContent)
	expectStatusOf(http.MethodGet, path, http.StatusNotFound)
	expectStatusOf(http.MethodDelete, path, http.StatusNotFound)
}

func TestHeartbeatLifecycle(t *testing.T) {
	f := newFake(t)
	status, h := call(t, f, http.MethodPost, "/v1/uptime/heartbeats", obj{"name": "nightly", "cron": "0 2 * * *"})
	expectStatus(t, status, http.StatusCreated, h)
	for key, want := range map[string]any{
		"graceSeconds": 120.0, "intervalSeconds": 86400.0, "status": "healthy", "paused": false, "team": nil,
		"escalationPolicyId": nil, "escalationPolicy": nil, "notifyOnRecover": true,
	} {
		if h[key] != want {
			t.Errorf("%s = %v, want %v", key, h[key], want)
		}
	}
	if url, _ := h["pingUrl"].(string); !strings.HasPrefix(url, f.URL+"/v1/uptime/heartbeats/") || !strings.HasSuffix(url, "/ping") {
		t.Errorf("pingUrl = %q", url)
	}
	id := h["id"].(string)
	if _, ok := f.Lookup("heartbeat", id); !ok {
		t.Error("heartbeat lookup not registered")
	}
	path := "/v1/uptime/heartbeats/" + id

	status, h = call(t, f, http.MethodPatch, path, obj{"cron": "*/5 * * * *", "grace": 30, "paused": true, "escalationPolicyId": policyID})
	expectStatus(t, status, http.StatusOK, h)
	if h["intervalSeconds"] != 300.0 || h["graceSeconds"] != 30.0 || h["status"] != "paused" || h["nextExpectedAt"] != nil {
		t.Fatalf("patched = %v", h)
	}
	if p, _ := h["escalationPolicy"].(obj); p == nil || p["id"] != policyID {
		t.Fatalf("escalationPolicy = %v", h["escalationPolicy"])
	}

	for _, tc := range []struct {
		body     obj
		fragment string
	}{
		{obj{"cron": "61 * * * *"}, "cron"},
		{obj{"name": nil}, "name"},
		{obj{"grace": nil}, "grace"},
		{obj{"escalationPolicyId": "00000000-0000-4000-8000-0000000000ff"}, "unknown escalation policy"},
	} {
		status, body := call(t, f, http.MethodPatch, path, tc.body)
		expectStatus(t, status, http.StatusBadRequest, body)
		expectMessage(t, body, tc.fragment)
	}

	status, body := call(t, f, http.MethodDelete, path, nil)
	expectStatus(t, status, http.StatusNoContent, body)
	status, body = call(t, f, http.MethodGet, path, nil)
	expectStatus(t, status, http.StatusNotFound, body)
}
