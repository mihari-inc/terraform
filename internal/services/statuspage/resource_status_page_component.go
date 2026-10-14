package statuspage

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure   = (*componentResource)(nil)
	_ resource.ResourceWithImportState = (*componentResource)(nil)
)

const componentImportFormat = "<status_page_id>/<component_id>"

// NewStatusPageComponentResource returns the mihari_status_page_component resource.
func NewStatusPageComponentResource() resource.Resource { return &componentResource{} }

type componentResource struct{ client *client.Client }

type componentModel struct {
	ID           types.String `tfsdk:"id"`
	StatusPageID types.String `tfsdk:"status_page_id"`
	SectionID    types.String `tfsdk:"section_id"`
	Name         types.String `tfsdk:"name"`
	DisplayName  types.String `tfsdk:"display_name"`
	Description  types.String `tfsdk:"description"`
	Visible      types.Bool   `tfsdk:"visible"`
	Position     types.Int64  `tfsdk:"position"`
	Status       types.String `tfsdk:"status"`
	MonitorID    types.String `tfsdk:"monitor_id"`
	HeartbeatID  types.String `tfsdk:"heartbeat_id"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func (r *componentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page_component"
}

func (r *componentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	sourceConflict := func(other string) []validator.String {
		return []validator.String{uuidValidator(), stringvalidator.ConflictsWith(path.MatchRoot(other))}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a component of a status page: a row whose status visitors see. Link it to a " +
			"monitor (`monitor_id`) or a heartbeat (`heartbeat_id`) to display its live state, or leave both unset " +
			"for a manual component whose `status` operators set. Components are free and unlimited.\n\n" +
			"Drift sources: deleting the linked monitor or heartbeat unlinks the component; deleting its section " +
			"clears `section_id`; drag-and-drop in the web UI changes `section_id` and `position`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Component ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_page_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "ID of the status page. Changing it recreates the component (incident and " +
					"maintenance links of the old component are lost).",
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"section_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of a section of the **same** page (HTTP 400 otherwise). Unset: the component " +
					"is listed in the unnamed group at the bottom of the page. Moving a component between sections is " +
					"an in-place update.",
				Validators: []validator.String{uuidValidator()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the component (1 to 255 characters, no surrounding whitespace).",
				Validators:          nameValidators(),
			},
			"display_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Public name overriding `name` on the status page (1 to 255 characters). Unset: `name` is shown.",
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, maxNameLength)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Help text shown next to the component. Unset clears it.",
				Validators:          []validator.String{nonEmpty()},
			},
			"visible": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the component is shown on the public page. Defaults to `true`.",
			},
			"position": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Order of the component within its section (ascending; ties are broken by " +
					"creation order). The server default is `0`. When unset, the position is not managed: reordering " +
					"in the web UI does not cause drift." + framework.UIOwnedNote,
				Validators: []validator.Int64{int64validator.Between(0, maxPosition)},
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Manual status: `operational` (server default), `degraded`, `partial_outage`, " +
					"`major_outage` or `maintenance`. For a component linked to a monitor or heartbeat, the page shows " +
					"the live state and uses this only as a fallback. **Leave it unset to let operators change it in " +
					"the web UI during incidents without drift**; when set, Terraform reverts UI changes." +
					framework.UIOwnedNote,
				Validators: []validator.String{stringvalidator.OneOf(componentStatus...)},
			},
			"monitor_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of a monitor of the organization whose live state the component shows. " +
					"Conflicts with `heartbeat_id`. Becomes null if the monitor is deleted.",
				Validators: sourceConflict("heartbeat_id"),
			},
			"heartbeat_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of a heartbeat of the organization whose live state the component shows. " +
					"Conflicts with `monitor_id`. Becomes null if the heartbeat is deleted.",
				Validators: sourceConflict("monitor_id"),
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *componentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *componentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg componentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	component, err := CreateComponent(ctx, r.client, plan.StatusPageID.ValueString(), componentRequest(plan, cfg))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create status page component", err)
		return
	}
	applyComponent(&plan, component)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *componentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state componentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	component, err := GetComponent(ctx, r.client, state.StatusPageID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read status page component", err)
		return
	}
	applyComponent(&state, component)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *componentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, prior componentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	component, err := UpdateComponent(ctx, r.client, prior.StatusPageID.ValueString(), prior.ID.ValueString(), componentRequest(plan, cfg))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update status page component", err)
		return
	}
	applyComponent(&plan, component)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *componentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state componentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteComponent(ctx, r.client, state.StatusPageID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete status page component", err)
	}
}

func (r *componentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	pageID, componentID, err := splitChildImportID(req.ID, componentImportFormat)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_page_id"), pageID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), componentID)...)
}

func componentRequest(plan, cfg componentModel) ComponentRequest {
	body := ComponentRequest{
		Name:        client.Value(plan.Name.ValueString()),
		DisplayName: framework.NullableString(plan.DisplayName),
		Description: framework.NullableString(plan.Description),
		SectionID:   framework.NullableString(plan.SectionID),
		Visible:     framework.OptBool(plan.Visible),
		Source:      componentSource(plan),
	}
	// Unset position/status: server default on create, untouched on update
	// (operators reorder components and set statuses in the web UI).
	if !cfg.Position.IsNull() {
		body.Position = framework.OptInt64(plan.Position)
	}
	if !cfg.Status.IsNull() {
		body.Status = framework.OptString(plan.Status)
	}
	return body
}

func componentSource(plan componentModel) client.Opt[ComponentSource] {
	if plan.MonitorID.IsUnknown() || plan.HeartbeatID.IsUnknown() {
		return client.Opt[ComponentSource]{}
	}
	switch {
	case !plan.MonitorID.IsNull():
		return client.Value(ComponentSource{Type: SourceMonitor, ID: plan.MonitorID.ValueString()})
	case !plan.HeartbeatID.IsNull():
		return client.Value(ComponentSource{Type: SourceHeartbeat, ID: plan.HeartbeatID.ValueString()})
	default:
		return client.Null[ComponentSource]()
	}
}

func applyComponent(m *componentModel, c *Component) {
	m.ID = types.StringValue(c.ID)
	m.StatusPageID = idValue(m.StatusPageID, c.StatusPageID)
	m.SectionID = nullableIDValue(m.SectionID, c.SectionID)
	m.Name = types.StringValue(c.Name)
	m.DisplayName = framework.StringPtr(c.DisplayName)
	m.Description = framework.StringPtr(c.Description)
	m.Visible = types.BoolValue(c.Visible)
	m.Position = types.Int64Value(c.Position)
	m.Status = types.StringValue(c.Status)
	m.CreatedAt = types.StringValue(c.CreatedAt)

	var monitorID, heartbeatID *string
	if c.Source != nil {
		id := c.Source.ID
		switch c.Source.Type {
		case SourceMonitor:
			monitorID = &id
		case SourceHeartbeat:
			heartbeatID = &id
		}
	}
	m.MonitorID = nullableIDValue(m.MonitorID, monitorID)
	m.HeartbeatID = nullableIDValue(m.HeartbeatID, heartbeatID)
}
