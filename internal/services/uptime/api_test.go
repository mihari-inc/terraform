package uptime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

const (
	testMonitorID   = "11111111-1111-4111-8111-111111111111"
	testHeartbeatID = "22222222-2222-4222-8222-222222222222"
	testPolicyID    = "33333333-3333-4333-8333-333333333333"
	testSourceID    = "44444444-4444-4444-8444-444444444444"
)

// monitorDetailJSON is a MonitorDetail as the platform serializes it (live
// metrics included, which the provider must ignore).
const monitorDetailJSON = `{
  "id": "` + testMonitorID + `", "name": "API", "type": "http", "method": "POST", "statusCode": 201,
  "target": "https://example.com", "status": "paused", "responseTimeMs": 120, "p95": null, "p99": null,
  "uptime": {"h24": 99.9, "d7": null, "d30": null, "d90": null}, "intervalSeconds": 120,
  "regions": ["EU-WEST-1"], "team": null, "tags": ["api", "api"], "escalationPolicyId": "` + testPolicyID + `",
  "paused": true, "lastCheckedAt": "2026-10-02T09:00:00.000Z", "lastCheckedRelative": "1m ago",
  "history": [], "days": [], "sslExpiresAt": null,
  "createdAt": "2026-10-01T09:00:00.000Z", "updatedAt": "2026-10-02T09:00:00.000Z",
  "responseSeries": [], "responseTimeline": [], "events": [], "incidents": [],
  "config": {
    "timeoutMs": 5000, "retries": 1, "degradedThresholdMs": 2000, "followRedirects": false,
    "requestHeaders": [{"key": "B", "value": "2"}, {"key": "A", "value": "1"}],
    "requestBody": "{}", "keyword": null, "expectedStatusCode": 201, "dnsRecordType": null,
    "dnsExpectedValue": null, "escalationPolicy": {"id": "` + testPolicyID + `", "name": "Primary"},
    "severityOnDown": null, "verifySsl": true, "sslExpiryThresholdDays": 30, "domainExpiryThresholdDays": null,
    "domainExpiresAt": null, "expiryAlertVia": null, "githubRepo": "acme/api", "dataSourceIds": ["` + testSourceID + `"]
  }
}`

const heartbeatDetailJSON = `{
  "id": "` + testHeartbeatID + `", "name": "nightly", "cron": "0 2 * * *", "cronHuman": "At 02:00",
  "intervalSeconds": 86400, "graceSeconds": 300, "status": "healthy", "lastPingAt": null,
  "lastPingRelative": "never", "nextExpectedAt": "2026-10-03T02:00:00.000Z", "nextExpectedRelative": "in 17h",
  "avgDuration": null, "totalRuns": 0, "totalMisses": 0, "region": "global", "team": "",
  "tags": ["billing"], "escalationPolicyId": null, "paused": false,
  "pingUrl": "https://platform.mihari.io/v1/uptime/heartbeats/0123456789abcdef01234567/ping",
  "history": [], "windows": [], "windowStats": {}, "pings": [], "incidents": [],
  "escalationPolicy": null, "notifyOnRecover": true, "pauseable": true,
  "createdAt": "2026-10-01T09:00:00.000Z", "updatedAt": "2026-10-01T09:00:00.000Z"
}`

type recorded struct {
	method, path string
	body         []byte
}

// serve answers status/body to every request and records the last one.
func serve(t *testing.T, status int, body string) (*client.Client, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading body: %v", err)
		}
		rec.method, rec.path, rec.body = r.Method, r.URL.Path, raw
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, rec
}

func assertJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("request body is not JSON: %v (%s)", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("request body\n got: %s\nwant: %s", gb, wb)
	}
}

func assertCall(t *testing.T, rec *recorded, method, path string) {
	t.Helper()
	if rec.method != method || rec.path != path {
		t.Fatalf("call = %s %s, want %s %s", rec.method, rec.path, method, path)
	}
}

func TestCreateMonitor_wire(t *testing.T) {
	c, rec := serve(t, http.StatusCreated, monitorDetailJSON)
	m, err := CreateMonitor(context.Background(), c, MonitorRequest{
		Name:           client.Value("API"),
		Type:           client.Value("http"),
		Target:         client.Value("https://example.com"),
		Method:         client.Value("POST"),
		Keyword:        client.Null[string](),
		RequestHeaders: client.Value([]MonitorHeader{{Key: "B", Value: "2"}, {Key: "A", Value: "1"}}),
		Regions:        client.Value([]string{"EU-WEST-1"}),
		Tags:           client.Value([]string{}),
		Paused:         client.Value(true),
		DataSourceIDs:  client.Value([]string{testSourceID}),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodPost, "/v1/uptime/monitors")
	// Unset fields are omitted (server defaults), explicit nulls are sent,
	// headers keep their order and use `key`.
	assertJSON(t, rec.body, `{
	  "name": "API", "type": "http", "target": "https://example.com", "method": "POST", "keyword": null,
	  "requestHeaders": [{"key": "B", "value": "2"}, {"key": "A", "value": "1"}],
	  "regions": ["EU-WEST-1"], "tags": [], "dataSourceIds": ["`+testSourceID+`"], "paused": true
	}`)

	if m.ID != testMonitorID || !m.IsPaused() || m.IntervalSeconds != 120 || m.Method == nil || *m.Method != "POST" {
		t.Fatalf("decoded monitor = %+v", m)
	}
	if m.EscalationPolicyID == nil || *m.EscalationPolicyID != testPolicyID {
		t.Fatalf("escalationPolicyId = %v", m.EscalationPolicyID)
	}
	cfg := m.Config
	if cfg.TimeoutMs != 5000 || cfg.Retries != 1 || cfg.DegradedThresholdMs != 2000 || cfg.FollowRedirects ||
		!cfg.VerifySSL || cfg.Keyword != nil || cfg.RequestBody == nil || *cfg.RequestBody != "{}" {
		t.Fatalf("decoded config = %+v", cfg)
	}
	if cfg.ExpectedStatusCode == nil || *cfg.ExpectedStatusCode != 201 {
		t.Fatalf("expectedStatusCode = %v", cfg.ExpectedStatusCode)
	}
	if cfg.SSLExpiryThresholdDays == nil || *cfg.SSLExpiryThresholdDays != 30 {
		t.Fatalf("sslExpiryThresholdDays = %v", cfg.SSLExpiryThresholdDays)
	}
	if len(cfg.RequestHeaders) != 2 || cfg.RequestHeaders[0].Key != "B" || cfg.RequestHeaders[1].Value != "1" {
		t.Fatalf("requestHeaders = %+v", cfg.RequestHeaders)
	}
	if cfg.GithubRepo == nil || *cfg.GithubRepo != "acme/api" || len(cfg.DataSourceIDs) != 1 {
		t.Fatalf("githubRepo/dataSourceIds = %v %v", cfg.GithubRepo, cfg.DataSourceIDs)
	}
}

func TestUpdateMonitor_sendsExplicitNulls(t *testing.T) {
	c, rec := serve(t, http.StatusOK, monitorDetailJSON)
	_, err := UpdateMonitor(context.Background(), c, testMonitorID, MonitorRequest{
		Name:                   client.Value("API"),
		Method:                 client.Null[string](),
		RequestBody:            client.Null[string](),
		SSLExpiryThresholdDays: client.Null[int64](),
		Team:                   client.Null[string](),
		EscalationPolicyID:     client.Null[string](),
		GithubRepo:             client.Null[string](),
		DNSExpectedValue:       client.Null[string](),
		IntervalSeconds:        client.Value(int64(300)),
		FollowRedirects:        client.Value(false),
		Paused:                 client.Value(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodPatch, "/v1/uptime/monitors/"+testMonitorID)
	assertJSON(t, rec.body, `{
	  "name": "API", "method": null, "requestBody": null, "sslExpiryThresholdDays": null, "team": null,
	  "escalationPolicyId": null, "githubRepo": null, "dnsExpectedValue": null,
	  "intervalSeconds": 300, "followRedirects": false, "paused": false
	}`)
}

func TestGetMonitor_requiresConfig(t *testing.T) {
	// A summary (no `config`) must never be mapped as a detail: it would reset
	// every probe setting in the state.
	c, _ := serve(t, http.StatusOK, `{"id":"`+testMonitorID+`","name":"API","type":"http","target":"x","status":"up"}`)
	_, err := GetMonitor(context.Background(), c, testMonitorID)
	if !errors.Is(err, errMissingConfig) {
		t.Fatalf("err = %v, want errMissingConfig", err)
	}
}

func TestGetMonitor_notFound(t *testing.T) {
	c, rec := serve(t, http.StatusNotFound, `{"statusCode":404,"message":"Monitor x not found","error":"Not Found"}`)
	_, err := GetMonitor(context.Background(), c, testMonitorID)
	if !client.IsNotFound(err) {
		t.Fatalf("err = %v, want a 404 APIError", err)
	}
	assertCall(t, rec, http.MethodGet, "/v1/uptime/monitors/"+testMonitorID)
}

func TestListMonitors_decodesSummaries(t *testing.T) {
	c, rec := serve(t, http.StatusOK, `[
	  {"id":"`+testMonitorID+`","name":"API","type":"tcp","method":null,"statusCode":200,"target":"db:5432",
	   "status":"down","intervalSeconds":60,"regions":["EU-WEST-1"],"team":"core","tags":[],
	   "escalationPolicyId":null,"paused":false,"lastCheckedAt":null,"createdAt":"2026-10-01T09:00:00.000Z",
	   "updatedAt":"2026-10-01T09:00:00.000Z","history":[],"days":[]}
	]`)
	got, err := ListMonitors(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodGet, "/v1/uptime/monitors")
	if len(got) != 1 || got[0].Type != "tcp" || got[0].Config != nil || got[0].Team == nil || *got[0].Team != "core" {
		t.Fatalf("decoded = %+v", got)
	}
}

func TestDeleteMonitor(t *testing.T) {
	c, rec := serve(t, http.StatusNoContent, "")
	if err := DeleteMonitor(context.Background(), c, testMonitorID); err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodDelete, "/v1/uptime/monitors/"+testMonitorID)

	c, _ = serve(t, http.StatusNotFound, `{"statusCode":404,"message":"gone","error":"Not Found"}`)
	if err := DeleteMonitor(context.Background(), c, testMonitorID); !client.IsNotFound(err) {
		t.Fatalf("err = %v, want 404", err)
	}
}

func TestMonitorIsPaused(t *testing.T) {
	for _, tc := range []struct {
		m    Monitor
		want bool
	}{
		{Monitor{Status: "up"}, false},
		{Monitor{Status: "paused"}, true},
		{Monitor{Status: "up", Paused: true}, true},
	} {
		if got := tc.m.IsPaused(); got != tc.want {
			t.Errorf("IsPaused(%+v) = %v, want %v", tc.m, got, tc.want)
		}
	}
}

func TestCreateHeartbeat_wire(t *testing.T) {
	c, rec := serve(t, http.StatusCreated, heartbeatDetailJSON)
	h, err := CreateHeartbeat(context.Background(), c, HeartbeatRequest{
		Name:               client.Value("nightly"),
		Cron:               client.Value("0 2 * * *"),
		Grace:              client.Value(int64(300)),
		Team:               client.Null[string](),
		Tags:               client.Value([]string{"billing"}),
		EscalationPolicyID: client.Null[string](),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodPost, "/v1/uptime/heartbeats")
	// The grace period is `grace` on input (and `graceSeconds` on output).
	assertJSON(t, rec.body, `{"name":"nightly","cron":"0 2 * * *","grace":300,"team":null,"tags":["billing"],"escalationPolicyId":null}`)
	if h.ID != testHeartbeatID || h.GraceSeconds != 300 || h.IntervalSeconds != 86400 || h.IsPaused() {
		t.Fatalf("decoded heartbeat = %+v", h)
	}
	if h.PingURL == "" || h.Region == nil || *h.Region != "global" || h.Team == nil || *h.Team != "" {
		t.Fatalf("decoded heartbeat = %+v", h)
	}
}

func TestUpdateHeartbeat_wire(t *testing.T) {
	c, rec := serve(t, http.StatusOK, heartbeatDetailJSON)
	_, err := UpdateHeartbeat(context.Background(), c, testHeartbeatID, HeartbeatRequest{
		Name:   client.Value("nightly"),
		Region: client.Null[string](),
		Paused: client.Value(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodPatch, "/v1/uptime/heartbeats/"+testHeartbeatID)
	assertJSON(t, rec.body, `{"name":"nightly","region":null,"paused":true}`)
}

func TestHeartbeatReads(t *testing.T) {
	c, rec := serve(t, http.StatusOK, heartbeatDetailJSON)
	h, err := GetHeartbeat(context.Background(), c, testHeartbeatID)
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodGet, "/v1/uptime/heartbeats/"+testHeartbeatID)
	if h.Cron != "0 2 * * *" || len(h.Tags) != 1 {
		t.Fatalf("decoded = %+v", h)
	}

	c, rec = serve(t, http.StatusOK, "["+heartbeatDetailJSON+"]")
	list, err := ListHeartbeats(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodGet, "/v1/uptime/heartbeats")
	if len(list) != 1 || list[0].ID != testHeartbeatID {
		t.Fatalf("decoded = %+v", list)
	}

	c, _ = serve(t, http.StatusOK, `{"name":"no id"}`)
	if _, err := GetHeartbeat(context.Background(), c, testHeartbeatID); err == nil {
		t.Fatal("a response without id must be an error")
	}
}

func TestDeleteHeartbeat(t *testing.T) {
	c, rec := serve(t, http.StatusNoContent, "")
	if err := DeleteHeartbeat(context.Background(), c, testHeartbeatID); err != nil {
		t.Fatal(err)
	}
	assertCall(t, rec, http.MethodDelete, "/v1/uptime/heartbeats/"+testHeartbeatID)
}

func TestAPIErrorsPropagate(t *testing.T) {
	c, _ := serve(t, http.StatusBadRequest,
		`{"statusCode":400,"message":["regions: unknown or disabled region US-EAST-1"],"error":"Bad Request"}`)
	_, err := CreateMonitor(context.Background(), c, MonitorRequest{Name: client.Value("x")})
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest ||
		apiErr.Messages[0] != "regions: unknown or disabled region US-EAST-1" {
		t.Fatalf("err = %#v", err)
	}
	_, err = UpdateHeartbeat(context.Background(), c, testHeartbeatID, HeartbeatRequest{})
	if !client.IsBadRequest(err) {
		t.Fatalf("err = %v, want 400", err)
	}
}
