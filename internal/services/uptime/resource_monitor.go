package uptime

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure        = (*monitorResource)(nil)
	_ resource.ResourceWithImportState      = (*monitorResource)(nil)
	_ resource.ResourceWithUpgradeState     = (*monitorResource)(nil)
	_ resource.ResourceWithConfigValidators = (*monitorResource)(nil)
)

// Monitor types and HTTP methods accepted by the API.
var (
	monitorTypes   = []string{"http", "tcp", "ping", "ssl", "dns", "browser"}
	httpMethods    = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}
	dnsRecordTypes = []string{"A", "AAAA", "CNAME", "MX", "TXT", "NS"}
)

// NewMonitorResource returns the mihari_monitor resource.
func NewMonitorResource() resource.Resource { return &monitorResource{} }

type monitorResource struct{ client *client.Client }

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 1,
		MarkdownDescription: "Manages an uptime monitor: an HTTP, TCP, ping, SSL certificate or DNS check run from " +
			"Mihari's probe regions.\n\n" +
			"~> **Billing.** Monitors and heartbeats share the organization's *Monitors & heartbeats* quota. On the " +
			"Free plan creating more than the included monitors fails with HTTP 403; on the Platform plan every monitor " +
			"beyond the included ones is billed monthly, and an `interval_seconds` below 60 is a billed Platform feature.\n\n" +
			"Settings that only one monitor `type` uses (for example `keyword` for `http`, `dns_record_type` for `dns`) " +
			"are rejected on the other types. Changing `type` updates the monitor in place.\n\n" +
			"Optional attributes with a server default (`interval_seconds`, `timeout_ms`, `regions`, `paused`, …) keep " +
			"their current value when removed from the configuration: set them explicitly to change them back.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Monitor ID (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name (1–255 characters, no leading or trailing spaces). Names do not have to be unique.",
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, 255), trimmedValidator{}},
			},
			"type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Check type: `http`, `tcp`, `ping` (TCP connect to port 443, then 80), `ssl` " +
					"(certificate validity and expiry), `dns` or `browser` (not executed yet: always reported as degraded). " +
					"Changing it updates the monitor in place.",
				Validators: []validator.String{stringvalidator.OneOf(monitorTypes...)},
			},
			"target": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "What to check: a URL for `http`, `host:port` for `tcp` and `ssl`, a hostname for " +
					"`ping` and `dns`.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), trimmedValidator{}},
			},
			"method": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "HTTP method (`http` only): `GET`, `POST`, `PUT`, `PATCH`, `DELETE` or `HEAD`. " +
					"When unset the probe uses `GET`.",
				Validators: []validator.String{stringvalidator.OneOf(httpMethods...)},
			},
			"expected_status_code": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "HTTP status code the response must have (`http` only, 100–599). The server " +
					"defaults to `200`.",
				Validators:    []validator.Int64{int64validator.Between(100, 599)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"keyword": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Text the response body must contain (`http` only, case-sensitive substring).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"request_body": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Request body (`http` only). Ignored by the probe for `GET` and `HEAD`. Stored and " +
					"returned in clear by the API; marked sensitive so it is redacted from plan output.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"request_headers": schema.ListNestedAttribute{
				Optional: true,
				MarkdownDescription: "Request headers (`http` only), sent in this order. Removing the attribute removes " +
					"every header. When the same name appears twice, the last value wins.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Header name, e.g. `Authorization`.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"value": schema.StringAttribute{
						Required:            true,
						Sensitive:           true,
						MarkdownDescription: "Header value. Marked sensitive: headers often carry credentials.",
					},
				}},
			},
			"follow_redirects": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Follow HTTP redirects (`http` only). The server defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"dns_record_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Record type to resolve (`dns` only): `A`, `AAAA`, `CNAME`, `MX`, `TXT` or `NS`. " +
					"When unset the probe resolves `A`.",
				Validators: []validator.String{stringvalidator.OneOf(dnsRecordTypes...)},
			},
			"dns_expected_value": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Value one of the resolved records must contain (`dns` only). When unset any " +
					"successful resolution is up.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"interval_seconds": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Seconds between checks, 30–86400. The server defaults to `60`. Values below 60 " +
					"require the Platform plan (HTTP 403 on Free) and are billed. Leaving the Platform plan raises " +
					"faster monitors to 60 seconds, which shows up as a change on the next plan.",
				Validators:    []validator.Int64{int64validator.Between(30, 86400)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"timeout_ms": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Check timeout in milliseconds, 1000–60000. The server defaults to `10000`.",
				Validators:          []validator.Int64{int64validator.Between(1000, 60000)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"retries": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Extra attempts within one check before it counts as failed, 0–10. The server " +
					"defaults to `2`.",
				Validators:    []validator.Int64{int64validator.Between(0, 10)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"degraded_threshold_ms": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "A successful check slower than this many milliseconds is reported as degraded " +
					"(minimum 100). The server defaults to `1000`.",
				Validators:    []validator.Int64{int64validator.AtLeast(100)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"verify_ssl": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Fail the check on an invalid certificate (`ssl` only: HTTP checks always verify " +
					"certificates). The server defaults to `true`.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"ssl_expiry_threshold_days": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "Report the monitor `degraded` when the certificate expires within this many " +
					"days (`ssl` only, 1–365). When unset the probe uses 14 days. `degraded` shows on status pages but " +
					"opens no incident and pages nobody: only an expired certificate, or an untrusted one unless " +
					"`verify_ssl = false`, makes the monitor `down`.",
				Validators: []validator.Int64{int64validator.Between(1, 365)},
			},
			"regions": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Probe region codes (see the `mihari_regions` data source). Every code must exist " +
					"and be enabled, otherwise the API rejects the monitor. The server defaults to `[\"EU-WEST-1\"]`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"team": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Owning team label (free text).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"tags": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
				MarkdownDescription: "Tags. Defaults to no tags: removing the attribute removes every tag.",
				Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"escalation_policy_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of the escalation policy (`mihari_escalation_policy`) paged when the monitor " +
					"goes down. Without a policy an incident is still opened, but nobody is paged. Deleting the policy " +
					"clears this value on the platform, which shows up as a change on the next plan.",
				Validators: []validator.String{uuidValidator()},
			},
			"github_repo": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "GitHub repository (`owner/repo`) the AI SRE inspects when investigating this monitor.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(githubRepoRegex, "must be a GitHub repository in the form owner/repo"),
				},
			},
			"data_source_ids": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "IDs of telemetry sources (`mihari_telemetry_source`) or error applications the AI " +
					"SRE correlates with this monitor. When unset, links made in the web UI are kept (and links to deleted " +
					"sources disappear); set `[]` to remove them." + framework.UIOwnedNote,
				Validators: []validator.Set{setvalidator.ValueStringsAre(uuidValidator())},
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether checks are paused. New monitors are active. Leave unset to let operators " +
					"pause and resume the monitor in the web UI without Terraform reverting it." + framework.UIOwnedNote,
			},
			"status": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Current status: `up`, `degraded`, `recovering`, `down`, `paused` or `maintenance`. " +
					"Changes on its own as checks run.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *monitorResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{monitorTypeValidator{}}
}

func (r *monitorResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return framework.V1StateUpgraders("mihari_monitor")
}

func (r *monitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := expandMonitor(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := CreateMonitor(ctx, r.client, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create monitor", err)
		return
	}
	m = r.confirmPaused(ctx, m, body.Paused, &resp.Diagnostics)
	state := flattenMonitor(m, plan.RequestHeaders, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := GetMonitor(ctx, r.client, prior.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read monitor", err)
		return
	}
	state := flattenMonitor(m, prior.RequestHeaders, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, prior monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := expandMonitor(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := UpdateMonitor(ctx, r.client, prior.ID.ValueString(), body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update monitor", err)
		return
	}
	m = r.confirmPaused(ctx, m, body.Paused, &resp.Diagnostics)
	state := flattenMonitor(m, plan.RequestHeaders, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// confirmPaused re-reads the monitor when a write asked for a paused state
// its response does not show yet: the platform pauses or resumes after
// applying the other fields, and the stored monitor is the source of truth.
func (r *monitorResource) confirmPaused(ctx context.Context, m *Monitor, want client.Opt[bool], diags *diag.Diagnostics) *Monitor {
	paused, ok := want.Get()
	if !ok || m.IsPaused() == paused {
		return m
	}
	fresh, err := GetMonitor(ctx, r.client, m.ID)
	if err != nil {
		diags.AddWarning("Unable to confirm the paused state of the monitor",
			"The monitor was saved, but re-reading it failed: "+err.Error())
		return m
	}
	return fresh
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteMonitor(ctx, r.client, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete monitor", err)
	}
}

func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByUUID(ctx, "monitor", req, resp)
}

// importByUUID imports by object ID, rejecting malformed IDs before any API
// call. The ID is lowercased: the API answers (and stores) lowercase UUIDs.
func importByUUID(ctx context.Context, label string, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.ToLower(strings.TrimSpace(req.ID))
	if !uuidRegex.MatchString(id) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the %s ID (a UUID, shown in the web UI URL), got %q.", label, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
