package uptime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

func resourceSchema(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp
}

// rawObject builds a value of r's schema where every attribute not in
// values is null.
func rawObject(t *testing.T, r resource.Resource, values map[string]tftypes.Value) (tftypes.Value, resource.SchemaResponse) {
	t.Helper()
	resp := resourceSchema(t, r)
	objType, ok := resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	if !ok {
		t.Fatal("schema type is not an object")
	}
	attrs := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if v, ok := values[name]; ok {
			attrs[name] = v
			continue
		}
		attrs[name] = tftypes.NewValue(typ, nil)
	}
	return tftypes.NewValue(objType, attrs), resp
}

// monitorConfig builds a mihari_monitor configuration where every attribute
// not in values is null.
func monitorConfig(t *testing.T, values map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	raw, resp := rawObject(t, NewMonitorResource(), values)
	return tfsdk.Config{Schema: resp.Schema, Raw: raw}
}

// Deleting an object that is already gone succeeds; other errors surface.
func TestDelete_notFoundIsSuccess(t *testing.T) {
	for _, tc := range []struct {
		status    int
		wantError bool
	}{
		{http.StatusNoContent, false},
		{http.StatusNotFound, false},
		{http.StatusForbidden, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
		}))
		c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range []resource.Resource{&monitorResource{client: c}, &heartbeatResource{client: c}} {
			raw, schemaResp := rawObject(t, r, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, testMonitorID)})
			var resp resource.DeleteResponse
			r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}, &resp)
			if resp.Diagnostics.HasError() != tc.wantError {
				t.Errorf("%T on HTTP %d: diagnostics = %v", r, tc.status, resp.Diagnostics)
			}
		}
		srv.Close()
	}
}

func TestSchemas_versionAndDescriptions(t *testing.T) {
	for _, r := range []resource.Resource{NewMonitorResource(), NewHeartbeatResource()} {
		s := resourceSchema(t, r).Schema
		if s.Version != 1 {
			t.Errorf("schema version = %d, want 1 (v1 state is refused by the upgrader)", s.Version)
		}
		if s.MarkdownDescription == "" {
			t.Error("missing resource description")
		}
		for name, a := range s.Attributes {
			if a.GetMarkdownDescription() == "" {
				t.Errorf("attribute %s has no MarkdownDescription", name)
			}
		}
	}
}

func TestDataSourceSchemas_descriptions(t *testing.T) {
	for _, newDS := range DataSources() {
		d := newDS()
		var meta datasource.MetadataResponse
		d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "mihari"}, &meta)
		var resp datasource.SchemaResponse
		d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		if diags := resp.Schema.ValidateImplementation(context.Background()); diags.HasError() {
			t.Fatalf("%s: %v", meta.TypeName, diags)
		}
		if resp.Schema.MarkdownDescription == "" {
			t.Errorf("%s: missing description", meta.TypeName)
		}
		for name, a := range resp.Schema.Attributes {
			if a.GetMarkdownDescription() == "" {
				t.Errorf("%s.%s has no MarkdownDescription", meta.TypeName, name)
			}
		}
	}
}

func TestUpgradeState_refusesV1(t *testing.T) {
	for _, tc := range []struct {
		name string
		r    resource.ResourceWithUpgradeState
	}{
		{"mihari_monitor", &monitorResource{}},
		{"mihari_heartbeat", &heartbeatResource{}},
	} {
		upgraders := tc.r.UpgradeState(context.Background())
		up, ok := upgraders[0]
		if !ok || len(upgraders) != 1 {
			t.Fatalf("%s: upgraders = %v, want exactly version 0", tc.name, upgraders)
		}
		var resp resource.UpgradeStateResponse
		up.StateUpgrader(context.Background(), resource.UpgradeStateRequest{}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatalf("%s: a v1 state must be refused", tc.name)
		}
		detail := resp.Diagnostics.Errors()[0].Detail()
		if !strings.Contains(detail, tc.name) || !strings.Contains(detail, framework.UpgradeGuideURL) {
			t.Errorf("%s: detail = %q", tc.name, detail)
		}
	}
}

func TestMonitorTypeValidator(t *testing.T) {
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	boolean := func(b bool) tftypes.Value { return tftypes.NewValue(tftypes.Bool, b) }
	num := func(n int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, n) }

	for _, tc := range []struct {
		name             string
		values           map[string]tftypes.Value
		errors, warnings int
	}{
		{"http settings on http", map[string]tftypes.Value{
			"type": str("http"), "method": str("POST"), "keyword": str("ok"), "follow_redirects": boolean(false),
			"expected_status_code": num(204),
		}, 0, 0},
		{"dns settings on dns", map[string]tftypes.Value{
			"type": str("dns"), "dns_record_type": str("MX"), "dns_expected_value": str("mx.example.com"),
		}, 0, 0},
		{"ssl settings on ssl", map[string]tftypes.Value{
			"type": str("ssl"), "verify_ssl": boolean(false), "ssl_expiry_threshold_days": num(7),
		}, 0, 0},
		{"http settings on tcp", map[string]tftypes.Value{
			"type": str("tcp"), "method": str("GET"), "expected_status_code": num(200), "follow_redirects": boolean(true),
		}, 3, 0},
		{"ssl settings on http only warn", map[string]tftypes.Value{
			"type": str("http"), "verify_ssl": boolean(false), "ssl_expiry_threshold_days": num(7),
		}, 0, 2},
		{"unknown type is not validated", map[string]tftypes.Value{
			"type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "keyword": str("ok"),
		}, 0, 0},
		{"unknown value is not validated", map[string]tftypes.Value{
			"type": str("tcp"), "keyword": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp resource.ValidateConfigResponse
			monitorTypeValidator{}.ValidateResource(context.Background(),
				resource.ValidateConfigRequest{Config: monitorConfig(t, tc.values)}, &resp)
			if got := resp.Diagnostics.ErrorsCount(); got != tc.errors {
				t.Errorf("errors = %d, want %d: %v", got, tc.errors, resp.Diagnostics)
			}
			if got := resp.Diagnostics.WarningsCount(); got != tc.warnings {
				t.Errorf("warnings = %d, want %d: %v", got, tc.warnings, resp.Diagnostics)
			}
		})
	}
}

// pausedServer answers writes with a stale (not paused) detail and reads
// with the paused one, counting reads.
func pausedServer(t *testing.T, stale, fresh string) (*client.Client, *atomic.Int32) {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			reads.Add(1)
			_, _ = w.Write([]byte(fresh))
			return
		}
		_, _ = w.Write([]byte(stale))
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, &reads
}

func TestConfirmPaused_rereadsWhenTheResponseIsStale(t *testing.T) {
	ctx := context.Background()
	stale := strings.Replace(strings.Replace(monitorDetailJSON, `"status": "paused"`, `"status": "up"`, 1),
		`"paused": true`, `"paused": false`, 1)
	c, reads := pausedServer(t, stale, monitorDetailJSON)
	r := &monitorResource{client: c}

	m, err := UpdateMonitor(ctx, c, testMonitorID, MonitorRequest{Paused: client.Value(true)})
	if err != nil {
		t.Fatal(err)
	}
	var diags diag.Diagnostics
	if got := r.confirmPaused(ctx, m, client.Value(true), &diags); !got.IsPaused() || reads.Load() != 1 {
		t.Fatalf("paused = %v after %d reads, want a re-read showing the pause", got.IsPaused(), reads.Load())
	}
	// Nothing requested, or already consistent: no extra call.
	r.confirmPaused(ctx, m, client.Opt[bool]{}, &diags)
	r.confirmPaused(ctx, m, client.Value(false), &diags)
	if reads.Load() != 1 || diags.HasError() {
		t.Fatalf("reads = %d, diags = %v", reads.Load(), diags)
	}

	hbFresh := strings.Replace(strings.Replace(heartbeatDetailJSON, `"status": "healthy"`, `"status": "paused"`, 1),
		`"paused": false`, `"paused": true`, 1)
	c, reads = pausedServer(t, heartbeatDetailJSON, hbFresh)
	hr := &heartbeatResource{client: c}
	h, err := UpdateHeartbeat(ctx, c, testHeartbeatID, HeartbeatRequest{Paused: client.Value(true)})
	if err != nil {
		t.Fatal(err)
	}
	if got := hr.confirmPaused(ctx, h, client.Value(true), &diags); !got.IsPaused() || reads.Load() != 1 {
		t.Fatalf("heartbeat paused = %v after %d reads", got.IsPaused(), reads.Load())
	}
}

func TestConfirmPaused_rereadFailureIsAWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	m := &Monitor{ID: testMonitorID, Status: "up", Config: &MonitorConfig{}}
	var diags diag.Diagnostics
	got := (&monitorResource{client: c}).confirmPaused(context.Background(), m, client.Value(true), &diags)
	if got != m || diags.HasError() || diags.WarningsCount() != 1 {
		t.Fatalf("got %+v, diags %v", got, diags)
	}
}

func TestPolicyIDFallback(t *testing.T) {
	m := decodeMonitor(t, strings.Replace(monitorDetailJSON, `"escalationPolicyId": "`+testPolicyID+`",`, ``, 1))
	if p := m.PolicyID(); p == nil || *p != testPolicyID {
		t.Fatalf("monitor policy = %v, want the resolved config.escalationPolicy.id", p)
	}
	m.Config.EscalationPolicy = nil
	if p := m.PolicyID(); p != nil {
		t.Fatalf("monitor policy = %v, want nil", *p)
	}

	h := Heartbeat{EscalationPolicy: &PolicyRef{ID: testPolicyID}}
	if p := h.PolicyID(); p == nil || *p != testPolicyID {
		t.Fatalf("heartbeat policy = %v", p)
	}
	raw := "other"
	h.EscalationPolicyID = &raw
	if p := h.PolicyID(); p == nil || *p != raw {
		t.Fatalf("the raw escalationPolicyId must win, got %v", p)
	}
}
