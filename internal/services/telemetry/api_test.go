package telemetry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

const testID = "11111111-2222-4333-8444-555555555555"

type call struct {
	Method string
	Path   string
	Query  string
	Body   string
	Type   string
}

// apiServer answers every request with status/body and records the calls.
func apiServer(t *testing.T, status int, body string) (*client.Client, func() []call) {
	t.Helper()
	var mu sync.Mutex
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading body: %v", err)
		}
		mu.Lock()
		calls = append(calls, call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw), Type: r.Header.Get("Content-Type")})
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing bearer token")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, func() []call {
		mu.Lock()
		defer mu.Unlock()
		return append([]call(nil), calls...)
	}
}

const sourceJSON = `{
  "id": "` + testID + `", "name": "api", "slug": "api", "description": null, "environment": "production",
  "signals": ["logs","traces"], "protocols": ["otlp","vector"], "platform": null, "paused": false,
  "tokenPrefix": "mih_ingest_0123456…", "publicKey": "0123456789abcdef0123456789abcdef", "dsn": null,
  "lastEventAt": null, "createdAt": "2026-10-02T09:00:01.000Z", "updatedAt": "2026-10-02T09:00:01.000Z"`

func onlyCall(t *testing.T, calls []call) call {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d: %+v", len(calls), calls)
	}
	return calls[0]
}

func assertJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("request body %q is not JSON: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation %q: %v", want, err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("body = %s, want %s", gb, wb)
	}
}

func TestCreateSource_sendsBodyAndDecodesToken(t *testing.T) {
	c, calls := apiServer(t, http.StatusCreated, sourceJSON+`, "ingestToken": "mih_ingest_0123456789abcdef0123456789abcdef01234567"}`)
	src, err := CreateSource(context.Background(), c, KindTelemetry, SourceRequest{
		Name:        client.Value("api"),
		Description: client.Null[string](),
		Signals:     client.Value([]string{"logs", "traces"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := onlyCall(t, calls())
	if got.Method != http.MethodPost || got.Path != "/v1/telemetry/sources" || got.Type != "application/json" {
		t.Fatalf("unexpected call %+v", got)
	}
	// Unset Optional+Computed fields are omitted, a cleared nullable one is null.
	assertJSON(t, got.Body, `{"name":"api","description":null,"signals":["logs","traces"]}`)
	if src.IngestToken == nil || *src.IngestToken != "mih_ingest_0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("ingest token not decoded: %+v", src.IngestToken)
	}
	if src.DSN != nil || src.Platform != nil || src.Description != nil {
		t.Fatalf("nulls must decode to nil pointers: %+v", src)
	}
	if len(src.Protocols) != 2 || src.TokenPrefix != "mih_ingest_0123456…" {
		t.Fatalf("unexpected decode: %+v", src)
	}
}

func TestUpdateSource_errorApplicationRoute(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, sourceJSON+`}`)
	src, err := UpdateSource(context.Background(), c, KindErrorApp, testID, SourceRequest{
		Name:        client.Value("web"),
		Description: client.Null[string](),
		Environment: client.Value("staging"),
		Platform:    client.Value("browser"),
		Paused:      client.Value(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := onlyCall(t, calls())
	if got.Method != http.MethodPatch || got.Path != "/v1/errors/applications/"+testID {
		t.Fatalf("unexpected call %+v", got)
	}
	assertJSON(t, got.Body, `{"name":"web","description":null,"environment":"staging","platform":"browser","paused":false}`)
	if src.IngestToken != nil {
		t.Fatalf("PATCH answers carry no token")
	}
}

func TestRotateSourceToken(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, sourceJSON+`, "ingestToken": "mih_ingest_ffff"}`)
	src, err := RotateSourceToken(context.Background(), c, KindTelemetry, testID)
	if err != nil {
		t.Fatal(err)
	}
	got := onlyCall(t, calls())
	if got.Method != http.MethodPost || got.Path != "/v1/telemetry/sources/"+testID+"/rotate-token" || got.Body != "" {
		t.Fatalf("unexpected call %+v", got)
	}
	if src.IngestToken == nil || *src.IngestToken != "mih_ingest_ffff" {
		t.Fatalf("token not decoded")
	}
}

func TestListSources_nameQuery(t *testing.T) {
	c, calls := apiServer(t, http.StatusOK, `[`+sourceJSON+`}]`)
	out, err := ListSources(context.Background(), c, KindTelemetry, "api logs")
	if err != nil {
		t.Fatal(err)
	}
	got := onlyCall(t, calls())
	if got.Method != http.MethodGet || got.Path != "/v1/telemetry/sources" || got.Query != "name=api+logs" {
		t.Fatalf("unexpected call %+v", got)
	}
	if len(out) != 1 || out[0].ID != testID {
		t.Fatalf("unexpected list %+v", out)
	}

	c, calls = apiServer(t, http.StatusOK, `[]`)
	if _, err := ListSources(context.Background(), c, KindErrorApp, ""); err != nil {
		t.Fatal(err)
	}
	if got := onlyCall(t, calls()); got.Path != "/v1/errors/applications" || got.Query != "" {
		t.Fatalf("unexpected call %+v", got)
	}
}

func TestGetAndDeleteSource_notFound(t *testing.T) {
	c, calls := apiServer(t, http.StatusNotFound, `{"statusCode":404,"message":"Data source x not found","error":"Not Found"}`)
	if _, err := GetSource(context.Background(), c, KindErrorApp, testID); !client.IsNotFound(err) {
		t.Fatalf("GET: expected a 404 error, got %v", err)
	}
	if err := DeleteSource(context.Background(), c, KindTelemetry, testID); !client.IsNotFound(err) {
		t.Fatalf("DELETE: expected a 404 error, got %v", err)
	}
	all := calls()
	if len(all) != 2 || all[0].Path != "/v1/errors/applications/"+testID || all[1].Method != http.MethodDelete {
		t.Fatalf("unexpected calls %+v", all)
	}
}

func TestDeleteSource_noContent(t *testing.T) {
	c, calls := apiServer(t, http.StatusNoContent, "")
	if err := DeleteSource(context.Background(), c, KindErrorApp, testID); err != nil {
		t.Fatal(err)
	}
	if got := onlyCall(t, calls()); got.Method != http.MethodDelete || got.Path != "/v1/errors/applications/"+testID {
		t.Fatalf("unexpected call %+v", got)
	}
}

func TestCreateSource_validationError(t *testing.T) {
	c, _ := apiServer(t, http.StatusBadRequest, `{"statusCode":400,"message":["signals must contain at least 1 elements"],"error":"Bad Request"}`)
	_, err := CreateSource(context.Background(), c, KindTelemetry, SourceRequest{Name: client.Value("x")})
	if !client.IsBadRequest(err) {
		t.Fatalf("expected a 400, got %v", err)
	}
}

func TestSourceRequest_emptyMarshalsToEmptyObject(t *testing.T) {
	b, err := json.Marshal(SourceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "{}" {
		t.Fatalf("unset fields must be omitted, got %s", b)
	}
}

// The resource request builders: Optional+Computed values are sent only when
// configured; description is sent as null when unset (clears it).
func TestTelemetrySourceRequest(t *testing.T) {
	ctx := context.Background()
	signals := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("traces"), types.StringValue("logs")})
	plan := telemetrySourceModel{
		Name:        types.StringValue("api"),
		Description: types.StringNull(),
		Environment: types.StringValue("production"), // planned from state
		Signals:     signals,
		Paused:      types.BoolValue(false), // planned from state
	}
	config := telemetrySourceModel{
		Environment: types.StringNull(),
		Signals:     types.SetNull(types.StringType),
		Paused:      types.BoolNull(),
	}
	var diags diag.Diagnostics
	body := (&telemetrySourceResource{}).request(ctx, plan, config, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, string(b), `{"name":"api","description":null,"signals":["logs","traces"]}`)

	config.Environment = types.StringValue("staging")
	config.Paused = types.BoolValue(true)
	plan.Environment, plan.Paused = config.Environment, config.Paused
	plan.Description = types.StringValue("pods")
	body = (&telemetrySourceResource{}).request(ctx, plan, config, &diags)
	b, err = json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, string(b), `{"name":"api","description":"pods","environment":"staging","signals":["logs","traces"],"paused":true}`)
}

func TestErrorApplicationRequest(t *testing.T) {
	plan := errorApplicationModel{
		Name:        types.StringValue("web"),
		Description: types.StringNull(),
		Environment: types.StringValue("production"),
		Platform:    types.StringValue("browser"),
		Paused:      types.BoolValue(false),
	}
	config := errorApplicationModel{Environment: types.StringNull(), Paused: types.BoolNull()}
	b, err := json.Marshal((&errorApplicationResource{}).request(plan, config))
	if err != nil {
		t.Fatal(err)
	}
	// Never signals: the API fixes them to ["errors"] for applications.
	assertJSON(t, string(b), `{"name":"web","description":null,"platform":"browser"}`)
}
