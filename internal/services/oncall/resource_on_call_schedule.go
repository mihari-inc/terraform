package oncall

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure      = (*scheduleResource)(nil)
	_ resource.ResourceWithImportState    = (*scheduleResource)(nil)
	_ resource.ResourceWithValidateConfig = (*scheduleResource)(nil)
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// namePattern rejects leading and trailing whitespace (the API trims names, so
// a padded name would never match its stored value). (?s): a name may span
// lines; only its ends are checked.
var namePattern = regexp.MustCompile(`(?s)^\S(.*\S)?$`)

// NewOnCallScheduleResource returns the mihari_on_call_schedule resource.
func NewOnCallScheduleResource() resource.Resource { return &scheduleResource{} }

type scheduleResource struct{ client *client.Client }

type scheduleModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Color            types.String `tfsdk:"color"`
	Timezone         types.String `tfsdk:"timezone"`
	Start            types.String `tfsdk:"start"`
	RotationType     types.String `tfsdk:"rotation_type"`
	Weekdays         types.Set    `tfsdk:"weekdays"`
	ShiftMinutes     types.Int64  `tfsdk:"shift_minutes"`
	Participants     types.List   `tfsdk:"participants"`
	ParticipantNames types.List   `tfsdk:"participant_names"`
	HandoffTime      types.String `tfsdk:"handoff_time"`
	ICSURL           types.String `tfsdk:"ics_url"`
	CreatedAt        types.String `tfsdk:"created_at"`
}

func (r *scheduleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_on_call_schedule"
}

const scheduleResourceDescription = "Manages an on-call schedule: a perpetual, gap-free rotation over an ordered list " +
	"of participants. Escalation policies page whoever is on call by targeting the schedule " +
	"(`mihari_escalation_policy` step target `{ type = \"schedule\", id = mihari_on_call_schedule.x.id }`).\n\n" +
	"**Applying a change hands the pager over immediately.** The rotation is recomputed from `start` on every read: " +
	"changing `participants` (adding, removing or reordering), `start`, `rotation_type`, `weekdays` or " +
	"`shift_minutes` can change who is on call right now and reshuffles every future shift.\n\n" +
	"**Billing.** On the Platform plan, every participant of a schedule targeted by an escalation step that pages " +
	"by SMS or phone call counts as a billable SMS/call responder: adding a participant can increase the invoice.\n\n" +
	"**Drift.** Offboarding a member removes them from `participants` server-side, and editing the rotation in the " +
	"web UI re-anchors `start`; the next plan shows both as changes to restore.\n\n" +
	"The schedule is never replaced: replacing it would change its ID (escalation policies would target a deleted " +
	"schedule) and its calendar feed URL (`ics_url`), breaking every calendar subscription. Destroying a schedule " +
	"that an escalation policy still targets fails (HTTP 409) until the policy no longer references it.\n\n" +
	"~> **Removing a schedule and its policy references in the same change fails.** Terraform destroys the " +
	"schedule before it updates the policies that referenced it, so the API answers HTTP 409 on every apply. " +
	"Apply the policy change first (`terraform apply -target=mihari_escalation_policy.<name>`), then apply again " +
	"to delete the schedule; or add `lifecycle { create_before_destroy = true }` to the schedule and apply once " +
	"before removing it, so Terraform updates the policies first."

func (r *scheduleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: scheduleResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Schedule ID (UUID). Use it as an escalation policy `schedule` target and to import the schedule.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name, 1–120 characters without leading or trailing spaces. Not unique.",
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, 120),
					stringvalidator.RegexMatches(namePattern, "must not start or end with whitespace"),
				},
			},
			"color": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(Colors[0]),
				MarkdownDescription: "Color of the schedule in the web UI: one of `" + strings.Join(Colors, "`, `") +
					"`. Defaults to `aqua`; removing the attribute resets it to `aqua`.",
				Validators: []validator.String{stringvalidator.OneOf(Colors...)},
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("UTC"),
				MarkdownDescription: "IANA time zone of the schedule (e.g. `Europe/Paris`). It sets how the schedule is " +
					"displayed and the zone `handoff_time` is expressed in; shifts themselves are computed from the " +
					"absolute instant `start` with fixed lengths in UTC, so they do not follow daylight-saving changes " +
					"(a 09:00 `Europe/Paris` hand-off anchored in winter happens at 10:00 local time in summer). " +
					"Defaults to `UTC`; removing the attribute resets it to `UTC`.",
				Validators: []validator.String{timezoneValidator{}},
			},
			"start": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "First hand-off, as an RFC 3339 timestamp with its UTC offset (e.g. " +
					"`2026-01-05T09:00:00+01:00`). Its time of day is the hand-off time of every shift. Compared as an " +
					"instant: `2026-01-05T09:00:00+01:00` and `2026-01-05T08:00:00Z` are the same value, and your " +
					"spelling is kept in state. An imported schedule spells it in its `timezone` (a configuration " +
					"written with another offset shows one in-place update that changes nothing server-side). " +
					"A `start` in the future puts the first participant on call until then.",
				Validators: []validator.String{startValidator{}},
			},
			"rotation_type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Cadence of the rotation:\n" +
					"  - `daily`: a new participant every 24 hours at the time of day of `start` (`shift_minutes` is 1440);\n" +
					"  - `weekly`: a hand-off on each day of `weekdays` (UTC weekdays), at the time of day of `start`; each shift lasts " +
					"until the next listed day (the last listed day's participant keeps the pager over the gap);\n" +
					"  - `custom`: a new participant every `shift_minutes` minutes from `start`.",
				Validators: []validator.String{stringvalidator.OneOf(RotationDaily, RotationWeekly, RotationCustom)},
			},
			"weekdays": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Hand-off days of a `weekly` rotation, as RRULE codes `MO`, `TU`, `WE`, `TH`, `FR`, " +
					"`SA`, `SU`. Required when `rotation_type` is `weekly`, must be omitted otherwise.\n\n" +
					"**Days are UTC weekdays**, not days in `timezone`: the platform hands off on each listed UTC " +
					"weekday at the UTC time of day of `start`. They only differ when the hand-off time falls on " +
					"another calendar day in UTC: Monday 00:30 in `Europe/Paris` is Sunday 23:30 UTC, so a Monday " +
					"00:30 Paris hand-off is written `SU`.",
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, len(Weekdays)),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(Weekdays...)),
				},
			},
			"shift_minutes": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: fmt.Sprintf("Length of each shift in minutes (%d–%d, e.g. `720` for 12 hours). "+
					"Required when `rotation_type` is `custom`; must be omitted for `weekly` (null in state); for "+
					"`daily` it is always `1440` (omit it or set `1440`).", MinShiftMinutes, MaxShiftMinutes),
				Validators:    []validator.Int64{int64validator.Between(MinShiftMinutes, MaxShiftMinutes)},
				PlanModifiers: []planmodifier.Int64{shiftMinutesModifier{}},
			},
			"participants": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				MarkdownDescription: fmt.Sprintf("Ordered rotation: user IDs (`data.mihari_member.<name>.user_id`, not the "+
					"membership `id`) of active members, 1–%d entries. Shift *k* goes to entry *k mod n*, so order "+
					"matters and duplicates weight the rotation (`[a, b, a]` gives `a` two shifts out of three). "+
					"Pending invitations cannot be participants.", MaxParticipants),
				Validators: []validator.List{
					listvalidator.SizeBetween(1, MaxParticipants),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(uuidPattern, "must be a user ID (UUID)")),
				},
			},
			"participant_names": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Display names of `participants`, in the same order (the user's name, or email when unnamed).",
				PlanModifiers:       []planmodifier.List{participantNamesModifier{}},
			},
			"handoff_time": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Time of day of the hand-offs (`HH:MM`), derived from `start` in `timezone`.",
				PlanModifiers:       []planmodifier.String{handoffTimeModifier{}},
			},
			"ics_url": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Private iCalendar feed of the schedule's shifts. **Secret:** anyone with the URL can " +
					"read participant names and the next 180 days of shifts without signing in.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *scheduleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig enforces the cadence rules of the API on the configuration,
// so they fail at plan time instead of mid-apply.
func (r *scheduleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg scheduleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.RotationType.IsNull() || cfg.RotationType.IsUnknown() {
		return
	}
	rotation := cfg.RotationType.ValueString()
	weekdaysSet := !cfg.Weekdays.IsNull() && !cfg.Weekdays.IsUnknown()
	shiftSet := !cfg.ShiftMinutes.IsNull() && !cfg.ShiftMinutes.IsUnknown()

	switch rotation {
	case RotationWeekly:
		if cfg.Weekdays.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("weekdays"), "Missing weekdays",
				`weekdays is required when rotation_type is "weekly": list the hand-off days, e.g. ["MO", "TH"].`)
		}
		if shiftSet {
			resp.Diagnostics.AddAttributeError(path.Root("shift_minutes"), "Unexpected shift_minutes",
				`shift_minutes must not be set when rotation_type is "weekly": each shift lasts until the next day `+
					`listed in weekdays. Use rotation_type = "custom" for a fixed shift length.`)
		}
	case RotationDaily:
		if weekdaysSet {
			resp.Diagnostics.AddAttributeError(path.Root("weekdays"), "Unexpected weekdays",
				`weekdays must not be set when rotation_type is "daily". Use rotation_type = "weekly" to hand off on given days.`)
		}
		if shiftSet && cfg.ShiftMinutes.ValueInt64() != DailyShiftMinutes {
			resp.Diagnostics.AddAttributeError(path.Root("shift_minutes"), "Invalid shift_minutes",
				fmt.Sprintf(`a daily rotation always lasts %d minutes; omit shift_minutes, or use rotation_type = "custom" `+
					`for a %d-minute shift.`, DailyShiftMinutes, cfg.ShiftMinutes.ValueInt64()))
		}
	case RotationCustom:
		if cfg.ShiftMinutes.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("shift_minutes"), "Missing shift_minutes",
				`shift_minutes is required when rotation_type is "custom", e.g. 720 for 12-hour shifts.`)
		}
		if weekdaysSet {
			resp.Diagnostics.AddAttributeError(path.Root("weekdays"), "Unexpected weekdays",
				`weekdays must not be set when rotation_type is "custom". Use rotation_type = "weekly" to hand off on given days.`)
		}
	}
}

func (r *scheduleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan scheduleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := buildScheduleRequest(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := CreateSchedule(ctx, r.client, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create on-call schedule", err)
		return
	}
	state := scheduleState(ctx, created, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scheduleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior scheduleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := GetSchedule(ctx, r.client, prior.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read on-call schedule", err)
		return
	}
	state := scheduleState(ctx, got, prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scheduleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior scheduleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := buildScheduleRequest(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := UpdateSchedule(ctx, r.client, prior.ID.ValueString(), body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update on-call schedule", err)
		return
	}
	state := scheduleState(ctx, updated, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scheduleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var prior scheduleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteSchedule(ctx, r.client, prior.ID.ValueString())
	if err == nil || client.IsNotFound(err) {
		return
	}
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		resp.Diagnostics.AddError("Unable to delete on-call schedule",
			fmt.Sprintf("The Mihari API answered HTTP 409 to %s %s:\n\n%s\n\nRemove the schedule from the steps of "+
				"these escalation policies first. When the schedule and the policy references to it are removed in "+
				"the same change, Terraform destroys the schedule before it updates the policies, so this error "+
				"repeats on every apply. Either apply the policy change first "+
				"(`terraform apply -target=mihari_escalation_policy.<name>`), then apply again to delete the "+
				"schedule; or add `lifecycle { create_before_destroy = true }` to the schedule and apply once "+
				"before removing it, so Terraform updates the policies first.",
				apiErr.Method, apiErr.Path, strings.Join(apiErr.Messages, "\n")))
		return
	}
	framework.AddAPIError(&resp.Diagnostics, "delete on-call schedule", err)
}

func (r *scheduleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if !uuidPattern.MatchString(id) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the on-call schedule ID (a UUID, visible in the web UI URL /on-call/<id>), got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// buildScheduleRequest turns the planned state into the full desired state
// for POST/PATCH. The cadence fields are always explicit (byDays [] and
// shiftMinutes null where they do not apply), because the API validates a
// PATCH against the merged stored ∪ patch values: omitting them while
// switching rotation_type would merge stale values.
func buildScheduleRequest(ctx context.Context, plan scheduleModel, diags *diag.Diagnostics) ScheduleRequest {
	anchor, err := toWireInstant(plan.Start.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("start"), "Invalid start", err.Error())
		return ScheduleRequest{}
	}

	var ids []string
	diags.Append(plan.Participants.ElementsAs(ctx, &ids, false)...)
	participants := make([]ParticipantInput, 0, len(ids))
	for _, id := range ids {
		participants = append(participants, ParticipantInput{UserID: id})
	}

	body := ScheduleRequest{
		Name:         client.Value(plan.Name.ValueString()),
		Color:        framework.OptString(plan.Color),
		Timezone:     framework.OptString(plan.Timezone),
		AnchorDate:   client.Value(anchor),
		RotationType: client.Value(plan.RotationType.ValueString()),
		Participants: client.Value(participants),
	}

	switch plan.RotationType.ValueString() {
	case RotationWeekly:
		var days []string
		diags.Append(plan.Weekdays.ElementsAs(ctx, &days, false)...)
		body.ByDays = client.Value(sortWeekdays(days))
		body.ShiftMinutes = client.Null[int64]()
	case RotationDaily:
		body.ByDays = client.Value([]string{})
		body.ShiftMinutes = client.Value(DailyShiftMinutes)
	default:
		body.ByDays = client.Value([]string{})
		body.ShiftMinutes = framework.OptInt64(plan.ShiftMinutes)
	}
	return body
}

// scheduleState maps an API response to state. prior is the plan
// (create/update) or the prior state (read/import): its spellings of start,
// timezone and participant IDs are kept when they are semantically equal to
// the API's canonical values.
func scheduleState(ctx context.Context, s *Schedule, prior scheduleModel, diags *diag.Diagnostics) scheduleModel {
	start, err := startFromAPI(prior.Start, s.AnchorDate, s.Timezone)
	if err != nil {
		diags.AddError("Unexpected API response", err.Error())
		return prior
	}
	ids, names := participantColumns(ctx, prior.Participants, s.Participants, diags)
	return scheduleModel{
		ID:               types.StringValue(s.ID),
		Name:             types.StringValue(s.Name),
		Color:            types.StringValue(s.Color),
		Timezone:         keepSpellingFold(prior.Timezone, s.Timezone),
		Start:            start,
		RotationType:     types.StringValue(s.RotationType),
		Weekdays:         weekdaysValue(s.ByDays),
		ShiftMinutes:     framework.Int64Ptr(s.ShiftMinutes),
		Participants:     ids,
		ParticipantNames: names,
		HandoffTime:      types.StringValue(s.HandoffTime),
		ICSURL:           types.StringValue(s.ICSURL),
		CreatedAt:        types.StringValue(s.CreatedAt),
	}
}

// participantColumns splits the API participants into the ordered ID and name
// lists, keeping the prior spelling (case) of each ID at the same position.
func participantColumns(ctx context.Context, prior types.List, api []Participant, diags *diag.Diagnostics) (types.List, types.List) {
	var priorIDs []types.String
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.ElementsAs(ctx, &priorIDs, false)...)
	}
	ids := make([]string, 0, len(api))
	names := make([]string, 0, len(api))
	for i, p := range api {
		id := p.UserID
		if i < len(priorIDs) && !priorIDs[i].IsUnknown() && strings.EqualFold(priorIDs[i].ValueString(), id) {
			id = priorIDs[i].ValueString()
		}
		ids = append(ids, id)
		names = append(names, p.Name)
	}
	return framework.StringList(ids), framework.StringList(names)
}

// weekdaysValue maps byDays: empty (daily/custom rotations) is null, matching
// a configuration that omits weekdays.
func weekdaysValue(days []string) types.Set {
	if len(days) == 0 {
		return types.SetNull(types.StringType)
	}
	return framework.StringSet(days)
}

// sortWeekdays dedupes and orders weekday codes Monday first, like the API
// stores them.
func sortWeekdays(days []string) []string {
	seen := map[string]bool{}
	for _, d := range days {
		seen[d] = true
	}
	out := make([]string, 0, len(seen))
	for _, d := range Weekdays {
		if seen[d] {
			out = append(out, d)
			delete(seen, d)
		}
	}
	// Unknown codes cannot pass validation; keep them anyway so the API names them.
	for _, d := range days {
		if seen[d] {
			out = append(out, d)
			delete(seen, d)
		}
	}
	return out
}
