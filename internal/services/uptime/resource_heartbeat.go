package uptime

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure    = (*heartbeatResource)(nil)
	_ resource.ResourceWithImportState  = (*heartbeatResource)(nil)
	_ resource.ResourceWithUpgradeState = (*heartbeatResource)(nil)
)

// NewHeartbeatResource returns the mihari_heartbeat resource.
func NewHeartbeatResource() resource.Resource { return &heartbeatResource{} }

type heartbeatResource struct{ client *client.Client }

type heartbeatModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Cron               types.String `tfsdk:"cron"`
	GraceSeconds       types.Int64  `tfsdk:"grace_seconds"`
	Team               types.String `tfsdk:"team"`
	Region             types.String `tfsdk:"region"`
	Tags               types.Set    `tfsdk:"tags"`
	EscalationPolicyID types.String `tfsdk:"escalation_policy_id"`
	Paused             types.Bool   `tfsdk:"paused"`
	PingURL            types.String `tfsdk:"ping_url"`
	IntervalSeconds    types.Int64  `tfsdk:"interval_seconds"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

func (r *heartbeatResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_heartbeat"
}

func (r *heartbeatResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 1,
		MarkdownDescription: "Manages a heartbeat (cron job monitor): your job calls `ping_url` every time it runs. " +
			"A scheduled run that does not check in within the grace period makes the heartbeat `late`; if the next run " +
			"does not check in either, the heartbeat is `missed`: Mihari opens an incident and pages " +
			"`escalation_policy_id`. A ping makes it `healthy` again.\n\n" +
			"~> **Billing.** Heartbeats count against the same *Monitors & heartbeats* quota as monitors: HTTP 403 " +
			"beyond the Free plan's allowance, billed monthly beyond the included ones on the Platform plan.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Heartbeat ID (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name (1–255 characters, no leading or trailing spaces).",
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, 255), trimmedValidator{}},
			},
			"cron": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Schedule of the job, evaluated in **UTC**: a 5-field cron expression " +
					"(`*/15 * * * *`), a 6-field one with leading seconds, or `@yearly`, `@monthly`, `@weekly`, `@daily`, " +
					"`@hourly`. Stored as written.",
				Validators: []validator.String{cronValidator{}},
			},
			"grace_seconds": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "How late a run may check in before the heartbeat is late, 0–86400 seconds. The " +
					"server defaults to `120`.",
				Validators:    []validator.Int64{int64validator.Between(0, 86400)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"team": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Owning team label (free text).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"region": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Free-text location label shown in the UI (heartbeats are passive: nothing runs " +
					"from a region).",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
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
				MarkdownDescription: "ID of the escalation policy (`mihari_escalation_policy`) paged when the " +
					"heartbeat is `missed` (two scheduled runs in a row without a ping). Deleting the policy clears this value on the platform, which shows up as a change on the " +
					"next plan.",
				Validators: []validator.String{uuidValidator()},
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether missed runs are ignored. New heartbeats are active. Leave unset to let " +
					"operators pause and resume the heartbeat in the web UI without Terraform reverting it." + framework.UIOwnedNote,
			},
			"ping_url": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "URL the job must `POST` to on every run (optional query parameters: `duration` in " +
					"milliseconds, `status` exit code). It embeds the heartbeat's secret token — anyone holding it can " +
					"report runs — and never changes.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"interval_seconds": schema.Int64Attribute{
				Computed: true,
				MarkdownDescription: "Expected seconds between runs, computed by the server from `cron` (the gap between " +
					"the next two runs when the schedule was last set: for irregular schedules such as weekdays only, it " +
					"depends on when that was).",
				PlanModifiers: []planmodifier.Int64{useStateWhenUnchanged{source: path.Root("cron")}},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *heartbeatResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return framework.V1StateUpgraders("mihari_heartbeat")
}

func (r *heartbeatResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

// expandHeartbeat builds the full desired state for POST/PATCH (same rules
// as expandMonitor; Update then drops an unchanged `cron`).
func expandHeartbeat(ctx context.Context, plan, cfg heartbeatModel, diags *diag.Diagnostics) HeartbeatRequest {
	return HeartbeatRequest{
		Name:               framework.OptString(plan.Name),
		Cron:               framework.OptString(plan.Cron),
		Grace:              configuredInt64(cfg.GraceSeconds, plan.GraceSeconds),
		Team:               framework.NullableString(plan.Team),
		Region:             framework.NullableString(plan.Region),
		Tags:               framework.OptStringSet(ctx, plan.Tags, true, diags),
		EscalationPolicyID: framework.NullableString(plan.EscalationPolicyID),
		Paused:             configuredBool(cfg.Paused, plan.Paused),
	}
}

func flattenHeartbeat(h *Heartbeat) heartbeatModel {
	return heartbeatModel{
		ID:                 types.StringValue(h.ID),
		Name:               types.StringValue(h.Name),
		Cron:               types.StringValue(h.Cron),
		GraceSeconds:       types.Int64Value(h.GraceSeconds),
		Team:               framework.StringPtr(h.Team),
		Region:             framework.StringPtr(h.Region),
		Tags:               stringSet(h.Tags),
		EscalationPolicyID: framework.StringPtr(h.PolicyID()),
		Paused:             types.BoolValue(h.IsPaused()),
		PingURL:            types.StringValue(h.PingURL),
		IntervalSeconds:    types.Int64Value(h.IntervalSeconds),
		CreatedAt:          types.StringValue(h.CreatedAt),
	}
}

func (r *heartbeatResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg heartbeatModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := expandHeartbeat(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	h, err := CreateHeartbeat(ctx, r.client, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create heartbeat", err)
		return
	}
	h = r.confirmPaused(ctx, h, body.Paused, &resp.Diagnostics)
	state := flattenHeartbeat(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *heartbeatResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior heartbeatModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	h, err := GetHeartbeat(ctx, r.client, prior.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read heartbeat", err)
		return
	}
	state := flattenHeartbeat(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *heartbeatResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, prior heartbeatModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := expandHeartbeat(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// `cron` is only sent when it changes: the platform treats any `cron` it
	// receives as a new schedule — it resets the next expected ping (which
	// would hide a late run behind an unrelated rename) and re-estimates
	// interval_seconds from the next two firings after *now*, a value that
	// varies over time for irregular schedules (weekdays, months).
	if plan.Cron.Equal(prior.Cron) {
		body.Cron = client.Opt[string]{}
	}

	h, err := UpdateHeartbeat(ctx, r.client, prior.ID.ValueString(), body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update heartbeat", err)
		return
	}
	h = r.confirmPaused(ctx, h, body.Paused, &resp.Diagnostics)
	state := flattenHeartbeat(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// confirmPaused re-reads the heartbeat when a write asked for a paused state
// its response does not show yet (see monitorResource.confirmPaused).
func (r *heartbeatResource) confirmPaused(ctx context.Context, h *Heartbeat, want client.Opt[bool], diags *diag.Diagnostics) *Heartbeat {
	paused, ok := want.Get()
	if !ok || h.IsPaused() == paused {
		return h
	}
	fresh, err := GetHeartbeat(ctx, r.client, h.ID)
	if err != nil {
		diags.AddWarning("Unable to confirm the paused state of the heartbeat",
			"The heartbeat was saved, but re-reading it failed: "+err.Error())
		return h
	}
	return fresh
}

func (r *heartbeatResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state heartbeatModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteHeartbeat(ctx, r.client, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete heartbeat", err)
	}
}

func (r *heartbeatResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByUUID(ctx, "heartbeat", req, resp)
}
