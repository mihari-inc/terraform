package uptime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func decodeMonitor(t *testing.T, raw string) *Monitor {
	t.Helper()
	var m Monitor
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestFlattenMonitor(t *testing.T) {
	var diags diag.Diagnostics
	m := decodeMonitor(t, monitorDetailJSON)
	got := flattenMonitor(m, types.ListNull(headerObjectType), &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	// Top-level and config fields land on the right attributes.
	checks := map[string]attr.Value{
		"method":               types.StringValue("POST"),
		"expected_status_code": types.Int64Value(201),
		"keyword":              types.StringNull(),
		"request_body":         types.StringValue("{}"),
		"interval_seconds":     types.Int64Value(120),
		"timeout_ms":           types.Int64Value(5000),
		"follow_redirects":     types.BoolValue(false),
		"ssl_expiry":           types.Int64Value(30),
		"team":                 types.StringNull(),
		"escalation_policy_id": types.StringValue(testPolicyID),
		"github_repo":          types.StringValue("acme/api"),
		"paused":               types.BoolValue(true),
		"status":               types.StringValue("paused"),
	}
	actual := map[string]attr.Value{
		"method": got.Method, "expected_status_code": got.ExpectedStatusCode, "keyword": got.Keyword,
		"request_body": got.RequestBody, "interval_seconds": got.IntervalSeconds, "timeout_ms": got.TimeoutMs,
		"follow_redirects": got.FollowRedirects, "ssl_expiry": got.SSLExpiryThresholdDays, "team": got.Team,
		"escalation_policy_id": got.EscalationPolicyID, "github_repo": got.GithubRepo, "paused": got.Paused,
		"status": got.Status,
	}
	for k, want := range checks {
		if !actual[k].Equal(want) {
			t.Errorf("%s = %s, want %s", k, actual[k], want)
		}
	}
	// Duplicate tags collapse into the set.
	if len(got.Tags.Elements()) != 1 {
		t.Errorf("tags = %s", got.Tags)
	}
	// Headers keep the API order (the order they are sent in).
	var headers []headerModel
	diags.Append(got.RequestHeaders.ElementsAs(context.Background(), &headers, false)...)
	if len(headers) != 2 || headers[0].Name.ValueString() != "B" || headers[1].Name.ValueString() != "A" {
		t.Errorf("headers = %+v", headers)
	}
}

func TestFlattenMonitor_emptyStringsAreNull(t *testing.T) {
	// A monitor created in the web UI stores "" for untouched text fields: they
	// must read as null, like an unset configuration attribute.
	m := decodeMonitor(t, `{"id":"`+testMonitorID+`","name":"x","type":"http","target":"x","status":"up",
	  "method":"","team":"","config":{"keyword":"","requestBody":"","dnsRecordType":"","githubRepo":"","requestHeaders":[]}}`)
	var diags diag.Diagnostics
	got := flattenMonitor(m, types.ListNull(headerObjectType), &diags)
	for name, v := range map[string]types.String{
		"method": got.Method, "team": got.Team, "keyword": got.Keyword, "request_body": got.RequestBody,
		"dns_record_type": got.DNSRecordType, "github_repo": got.GithubRepo,
	} {
		if !v.IsNull() {
			t.Errorf("%s = %s, want null", name, v)
		}
	}
	if !got.RequestHeaders.IsNull() {
		t.Errorf("request_headers = %s, want null when unset and empty", got.RequestHeaders)
	}
	if got.Tags.IsNull() || got.Regions.IsNull() || got.DataSourceIDs.IsNull() {
		t.Error("collections with a server default must be known (empty), never null")
	}
}

func TestFlattenHeaders_keepsConfiguredEmptyList(t *testing.T) {
	var diags diag.Diagnostics
	empty := types.ListValueMust(headerObjectType, nil)
	if got := flattenHeaders(nil, empty, &diags); got.IsNull() || len(got.Elements()) != 0 {
		t.Fatalf("request_headers = [] in the configuration must stay [], got %s", got)
	}
}

func TestExpandMonitor_optionalVsComputed(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	plan := monitorModel{
		Name: types.StringValue("API"), Type: types.StringValue("http"), Target: types.StringValue("https://x"),
		Method: types.StringNull(), ExpectedStatusCode: types.Int64Value(200), Keyword: types.StringNull(),
		RequestBody: types.StringNull(), RequestHeaders: types.ListNull(headerObjectType),
		FollowRedirects: types.BoolValue(true), DNSRecordType: types.StringNull(), DNSExpectedValue: types.StringNull(),
		IntervalSeconds: types.Int64Value(120), TimeoutMs: types.Int64Unknown(), Retries: types.Int64Value(2),
		DegradedThresholdMs: types.Int64Value(1000), VerifySSL: types.BoolValue(true),
		SSLExpiryThresholdDays: types.Int64Null(), Regions: types.SetUnknown(types.StringType),
		Team: types.StringNull(), Tags: types.SetValueMust(types.StringType, nil), EscalationPolicyID: types.StringNull(),
		GithubRepo: types.StringNull(), DataSourceIDs: types.SetUnknown(types.StringType), Paused: types.BoolValue(false),
	}
	// Only interval_seconds is written in the configuration among the
	// Optional+Computed attributes: the others keep the server's value.
	cfg := monitorModel{
		ExpectedStatusCode: types.Int64Null(), FollowRedirects: types.BoolNull(), IntervalSeconds: types.Int64Value(120),
		TimeoutMs: types.Int64Null(), Retries: types.Int64Null(), DegradedThresholdMs: types.Int64Null(),
		VerifySSL: types.BoolNull(), Regions: types.SetNull(types.StringType), DataSourceIDs: types.SetNull(types.StringType),
		Paused: types.BoolNull(),
	}
	body := expandMonitor(ctx, plan, cfg, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, raw, `{
	  "name": "API", "type": "http", "target": "https://x", "method": null, "keyword": null, "requestBody": null,
	  "requestHeaders": [], "dnsRecordType": null, "dnsExpectedValue": null, "intervalSeconds": 120,
	  "sslExpiryThresholdDays": null, "team": null, "tags": [], "escalationPolicyId": null, "githubRepo": null
	}`)
}

func TestExpandHeartbeat(t *testing.T) {
	var diags diag.Diagnostics
	plan := heartbeatModel{
		Name: types.StringValue("nightly"), Cron: types.StringValue("@daily"), GraceSeconds: types.Int64Value(120),
		Team: types.StringNull(), Region: types.StringValue("global"), Tags: types.SetValueMust(types.StringType, nil),
		EscalationPolicyID: types.StringNull(), Paused: types.BoolValue(true),
	}
	cfg := heartbeatModel{GraceSeconds: types.Int64Null(), Paused: types.BoolValue(true)}
	raw, err := json.Marshal(expandHeartbeat(context.Background(), plan, cfg, &diags))
	if err != nil || diags.HasError() {
		t.Fatal(err, diags)
	}
	assertJSON(t, raw, `{"name":"nightly","cron":"@daily","team":null,"region":"global","tags":[],"escalationPolicyId":null,"paused":true}`)
}

func TestCronValidator(t *testing.T) {
	ctx := context.Background()
	for expr, ok := range map[string]bool{
		"*/15 * * * *":    true,
		"0 */2 * * * *":   true,
		"0 2 * * MON-FRI": true,
		"@daily":          true,
		"@hourly":         true,
		"@reboot":         false,
		"@annually":       false,
		"* * * *":         false,
		"* * * * * * *":   false,
		" 0 2 * * *":      false,
		"":                false,
	} {
		var resp validator.StringResponse
		cronValidator{}.ValidateString(ctx, validator.StringRequest{Path: path.Root("cron"), ConfigValue: types.StringValue(expr)}, &resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("cron %q: valid = %v, want %v", expr, !resp.Diagnostics.HasError(), ok)
		}
	}
	var resp validator.StringResponse
	cronValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	if resp.Diagnostics.HasError() {
		t.Error("an unknown cron must not be validated")
	}
}
