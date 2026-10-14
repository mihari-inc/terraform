package oncall

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ datasource.DataSourceWithConfigure        = (*scheduleDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*scheduleDataSource)(nil)
)

// NewOnCallScheduleDataSource returns the mihari_on_call_schedule data source.
func NewOnCallScheduleDataSource() datasource.DataSource { return &scheduleDataSource{} }

type scheduleDataSource struct{ client *client.Client }

type scheduleDataModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Color               types.String `tfsdk:"color"`
	Timezone            types.String `tfsdk:"timezone"`
	Start               types.String `tfsdk:"start"`
	RotationType        types.String `tfsdk:"rotation_type"`
	Weekdays            types.Set    `tfsdk:"weekdays"`
	ShiftMinutes        types.Int64  `tfsdk:"shift_minutes"`
	Participants        types.List   `tfsdk:"participants"`
	ParticipantNames    types.List   `tfsdk:"participant_names"`
	HandoffTime         types.String `tfsdk:"handoff_time"`
	ICSURL              types.String `tfsdk:"ics_url"`
	CreatedAt           types.String `tfsdk:"created_at"`
	CurrentOnCallUserID types.String `tfsdk:"current_on_call_user_id"`
	CurrentOnCallName   types.String `tfsdk:"current_on_call_name"`
	NextHandoffAt       types.String `tfsdk:"next_handoff_at"`
}

func (d *scheduleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_on_call_schedule"
}

func (d *scheduleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads an on-call schedule by `id` or by exact `name`, including who is on call at read " +
			"time. Set exactly one of `id` and `name`; reading by a name that several schedules share is an error.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Schedule ID. Exactly one of `id` and `name` must be set.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidPattern, "must be a schedule ID (UUID)"),
				},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exact, case-sensitive schedule name. Exactly one of `id` and `name` must be set.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"color":         computed("Color of the schedule in the web UI."),
			"timezone":      computed("IANA time zone of the schedule."),
			"start":         computed("First hand-off (RFC 3339), written in the schedule's `timezone`."),
			"rotation_type": computed("`daily`, `weekly` or `custom`."),
			"weekdays": schema.SetAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Hand-off days (`MO`…`SU`) of a `weekly` rotation; null for other rotation types.",
			},
			"shift_minutes": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Shift length in minutes (`1440` for `daily`); null for a `weekly` rotation.",
			},
			"participants": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Ordered rotation of user IDs.",
			},
			"participant_names": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Display names of `participants`, in the same order.",
			},
			"handoff_time": computed("Time of day of the hand-offs (`HH:MM`) in `timezone`."),
			"ics_url": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Private iCalendar feed of the schedule's shifts. **Secret:** anyone with the URL " +
					"can read participant names and upcoming shifts.",
			},
			"created_at": computed("Creation timestamp (RFC 3339)."),
			"current_on_call_user_id": computed("User ID of the participant on call when the data source was read " +
				"(the nominal rotation, before vacation skips). Changes with every hand-off."),
			"current_on_call_name": computed("Display name of the participant on call when the data source was read."),
			"next_handoff_at":      computed("Next hand-off (RFC 3339, UTC) after the read; null when the schedule has no participants."),
		},
	}
}

func (d *scheduleDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *scheduleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *scheduleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg scheduleDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := cfg.ID.ValueString()
	if cfg.ID.IsNull() {
		id = d.findIDByName(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	s, err := GetSchedule(ctx, d.client, id)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "On-call schedule not found",
			fmt.Sprintf("No on-call schedule of the organization has the ID %q.", id))
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read on-call schedule", err)
		return
	}

	state := scheduleDataState(ctx, s, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// A configured id keeps its spelling (UUIDs are case-insensitive).
	if !cfg.ID.IsNull() && strings.EqualFold(cfg.ID.ValueString(), s.ID) {
		state.ID = cfg.ID
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findIDByName resolves an exact, case-sensitive name. The server-side
// filter only narrows the list: names are compared here.
func (d *scheduleDataSource) findIDByName(ctx context.Context, name string, diags *diag.Diagnostics) string {
	list, err := ListSchedules(ctx, d.client, name)
	if err != nil {
		framework.AddAPIError(diags, "list on-call schedules", err)
		return ""
	}
	var ids []string
	for _, s := range list {
		if s.Name == name {
			ids = append(ids, s.ID)
		}
	}
	switch len(ids) {
	case 0:
		diags.AddAttributeError(path.Root("name"), "On-call schedule not found",
			fmt.Sprintf("No on-call schedule of the organization is named %q.", name))
	case 1:
		return ids[0]
	default:
		diags.AddAttributeError(path.Root("name"), "Ambiguous on-call schedule name",
			fmt.Sprintf("%d on-call schedules are named %q (IDs %s). Schedule names are not unique: read it by id instead.",
				len(ids), name, strings.Join(ids, ", ")))
	}
	return ""
}

func scheduleDataState(ctx context.Context, s *Schedule, diags *diag.Diagnostics) scheduleDataModel {
	start, err := startFromAPI(types.StringNull(), s.AnchorDate, s.Timezone)
	if err != nil {
		diags.AddError("Unexpected API response", err.Error())
		return scheduleDataModel{}
	}
	ids, names := participantColumns(ctx, types.ListNull(types.StringType), s.Participants, diags)
	out := scheduleDataModel{
		ID:                  types.StringValue(s.ID),
		Name:                types.StringValue(s.Name),
		Color:               types.StringValue(s.Color),
		Timezone:            types.StringValue(s.Timezone),
		Start:               start,
		RotationType:        types.StringValue(s.RotationType),
		Weekdays:            weekdaysValue(s.ByDays),
		ShiftMinutes:        framework.Int64Ptr(s.ShiftMinutes),
		Participants:        ids,
		ParticipantNames:    names,
		HandoffTime:         types.StringValue(s.HandoffTime),
		ICSURL:              types.StringValue(s.ICSURL),
		CreatedAt:           types.StringValue(s.CreatedAt),
		CurrentOnCallUserID: types.StringNull(),
		CurrentOnCallName:   types.StringNull(),
		NextHandoffAt:       framework.StringPtr(s.NextHandoffAt),
	}
	if s.CurrentOnCall != nil {
		out.CurrentOnCallUserID = framework.StringPtr(s.CurrentOnCall.UserID)
		out.CurrentOnCallName = framework.StringPtr(s.CurrentOnCall.Name)
	}
	return out
}
