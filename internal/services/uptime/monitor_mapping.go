package uptime

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

// monitorModel is the Terraform model of mihari_monitor. The data source
// embeds it (every attribute computed there).
type monitorModel struct {
	ID                     types.String `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	Type                   types.String `tfsdk:"type"`
	Target                 types.String `tfsdk:"target"`
	Method                 types.String `tfsdk:"method"`
	ExpectedStatusCode     types.Int64  `tfsdk:"expected_status_code"`
	Keyword                types.String `tfsdk:"keyword"`
	RequestBody            types.String `tfsdk:"request_body"`
	RequestHeaders         types.List   `tfsdk:"request_headers"`
	FollowRedirects        types.Bool   `tfsdk:"follow_redirects"`
	DNSRecordType          types.String `tfsdk:"dns_record_type"`
	DNSExpectedValue       types.String `tfsdk:"dns_expected_value"`
	IntervalSeconds        types.Int64  `tfsdk:"interval_seconds"`
	TimeoutMs              types.Int64  `tfsdk:"timeout_ms"`
	Retries                types.Int64  `tfsdk:"retries"`
	DegradedThresholdMs    types.Int64  `tfsdk:"degraded_threshold_ms"`
	VerifySSL              types.Bool   `tfsdk:"verify_ssl"`
	SSLExpiryThresholdDays types.Int64  `tfsdk:"ssl_expiry_threshold_days"`
	Regions                types.Set    `tfsdk:"regions"`
	Team                   types.String `tfsdk:"team"`
	Tags                   types.Set    `tfsdk:"tags"`
	EscalationPolicyID     types.String `tfsdk:"escalation_policy_id"`
	GithubRepo             types.String `tfsdk:"github_repo"`
	DataSourceIDs          types.Set    `tfsdk:"data_source_ids"`
	Paused                 types.Bool   `tfsdk:"paused"`
	Status                 types.String `tfsdk:"status"`
	CreatedAt              types.String `tfsdk:"created_at"`
}

// headerModel is one element of request_headers.
type headerModel struct {
	Name  types.String `tfsdk:"name"`
	Value types.String `tfsdk:"value"`
}

var headerObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":  types.StringType,
	"value": types.StringType,
}}

// ── Terraform → API ────────────────────────────────────────────────────────

// expandMonitor builds the full desired state for POST/PATCH.
//
//   - Required attributes are always sent.
//   - Plain Optional attributes are sent as null when unset, so removing them
//     from the configuration clears them server-side.
//   - Optional+Computed attributes are sent only when the configuration sets
//     them; otherwise the server keeps its default (create) or the current
//     value (update), which may have been changed in the web UI.
func expandMonitor(ctx context.Context, plan, cfg monitorModel, diags *diag.Diagnostics) MonitorRequest {
	return MonitorRequest{
		Name:                   framework.OptString(plan.Name),
		Type:                   framework.OptString(plan.Type),
		Target:                 framework.OptString(plan.Target),
		Method:                 framework.NullableString(plan.Method),
		ExpectedStatusCode:     configuredInt64(cfg.ExpectedStatusCode, plan.ExpectedStatusCode),
		Keyword:                framework.NullableString(plan.Keyword),
		RequestBody:            framework.NullableString(plan.RequestBody),
		RequestHeaders:         expandHeaders(ctx, plan.RequestHeaders, diags),
		FollowRedirects:        configuredBool(cfg.FollowRedirects, plan.FollowRedirects),
		DNSRecordType:          framework.NullableString(plan.DNSRecordType),
		DNSExpectedValue:       framework.NullableString(plan.DNSExpectedValue),
		IntervalSeconds:        configuredInt64(cfg.IntervalSeconds, plan.IntervalSeconds),
		TimeoutMs:              configuredInt64(cfg.TimeoutMs, plan.TimeoutMs),
		Retries:                configuredInt64(cfg.Retries, plan.Retries),
		DegradedThresholdMs:    configuredInt64(cfg.DegradedThresholdMs, plan.DegradedThresholdMs),
		VerifySSL:              configuredBool(cfg.VerifySSL, plan.VerifySSL),
		SSLExpiryThresholdDays: framework.NullableInt64(plan.SSLExpiryThresholdDays),
		Regions:                configuredSet(ctx, cfg.Regions, plan.Regions, diags),
		Team:                   framework.NullableString(plan.Team),
		Tags:                   framework.OptStringSet(ctx, plan.Tags, true, diags),
		EscalationPolicyID:     framework.NullableString(plan.EscalationPolicyID),
		GithubRepo:             framework.NullableString(plan.GithubRepo),
		DataSourceIDs:          configuredSet(ctx, cfg.DataSourceIDs, plan.DataSourceIDs, diags),
		Paused:                 configuredBool(cfg.Paused, plan.Paused),
	}
}

// expandHeaders always sends the list: an unset attribute means "no headers".
func expandHeaders(ctx context.Context, v types.List, diags *diag.Diagnostics) client.Opt[[]MonitorHeader] {
	if v.IsUnknown() {
		return client.Opt[[]MonitorHeader]{}
	}
	out := []MonitorHeader{}
	if v.IsNull() {
		return client.Value(out)
	}
	var headers []headerModel
	diags.Append(v.ElementsAs(ctx, &headers, false)...)
	for _, h := range headers {
		out = append(out, MonitorHeader{Key: h.Name.ValueString(), Value: h.Value.ValueString()})
	}
	return client.Value(out)
}

func configuredInt64(cfg, plan types.Int64) client.Opt[int64] {
	if cfg.IsNull() {
		return client.Opt[int64]{}
	}
	return framework.OptInt64(plan)
}

func configuredBool(cfg, plan types.Bool) client.Opt[bool] {
	if cfg.IsNull() {
		return client.Opt[bool]{}
	}
	return framework.OptBool(plan)
}

func configuredSet(ctx context.Context, cfg, plan types.Set, diags *diag.Diagnostics) client.Opt[[]string] {
	if cfg.IsNull() {
		return client.Opt[[]string]{}
	}
	return framework.OptStringSet(ctx, plan, false, diags)
}

// ── API → Terraform ────────────────────────────────────────────────────────

// flattenMonitor maps a MonitorDetail. priorHeaders is the planned or prior
// request_headers value: an empty header list stays null when the
// configuration does not set the attribute.
func flattenMonitor(m *Monitor, priorHeaders types.List, diags *diag.Diagnostics) monitorModel {
	cfg := m.Config
	if cfg == nil {
		cfg = &MonitorConfig{}
	}
	return monitorModel{
		ID:                     types.StringValue(m.ID),
		Name:                   types.StringValue(m.Name),
		Type:                   types.StringValue(m.Type),
		Target:                 types.StringValue(m.Target),
		Method:                 framework.StringPtr(m.Method),
		ExpectedStatusCode:     framework.Int64Ptr(cfg.ExpectedStatusCode),
		Keyword:                framework.StringPtr(cfg.Keyword),
		RequestBody:            framework.StringPtr(cfg.RequestBody),
		RequestHeaders:         flattenHeaders(cfg.RequestHeaders, priorHeaders, diags),
		FollowRedirects:        types.BoolValue(cfg.FollowRedirects),
		DNSRecordType:          framework.StringPtr(cfg.DNSRecordType),
		DNSExpectedValue:       framework.StringPtr(cfg.DNSExpectedValue),
		IntervalSeconds:        types.Int64Value(m.IntervalSeconds),
		TimeoutMs:              types.Int64Value(cfg.TimeoutMs),
		Retries:                types.Int64Value(cfg.Retries),
		DegradedThresholdMs:    types.Int64Value(cfg.DegradedThresholdMs),
		VerifySSL:              types.BoolValue(cfg.VerifySSL),
		SSLExpiryThresholdDays: framework.Int64Ptr(cfg.SSLExpiryThresholdDays),
		Regions:                stringSet(m.Regions),
		Team:                   framework.StringPtr(m.Team),
		Tags:                   stringSet(m.Tags),
		EscalationPolicyID:     framework.StringPtr(m.PolicyID()),
		GithubRepo:             framework.StringPtr(cfg.GithubRepo),
		DataSourceIDs:          stringSet(cfg.DataSourceIDs),
		Paused:                 types.BoolValue(m.IsPaused()),
		Status:                 types.StringValue(m.Status),
		CreatedAt:              types.StringValue(m.CreatedAt),
	}
}

// flattenHeaders keeps the API order (headers are sent in that order).
func flattenHeaders(headers []MonitorHeader, prior types.List, diags *diag.Diagnostics) types.List {
	if len(headers) == 0 && (prior.IsNull() || prior.IsUnknown()) {
		return types.ListNull(headerObjectType)
	}
	elems := make([]attr.Value, 0, len(headers))
	for _, h := range headers {
		obj, d := types.ObjectValue(headerObjectType.AttrTypes, map[string]attr.Value{
			"name":  types.StringValue(h.Key),
			"value": types.StringValue(h.Value),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(headerObjectType, elems)
	diags.Append(d...)
	return list
}

// stringSet builds a known (never null) set, dropping duplicates: the API
// stores tags as a JSON array that may repeat a value.
func stringSet(values []string) types.Set {
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			unique = append(unique, v)
		}
	}
	sort.Strings(unique)
	return framework.StringSet(unique)
}
