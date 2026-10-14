package statuspage

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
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
	_ resource.ResourceWithConfigure   = (*sectionResource)(nil)
	_ resource.ResourceWithImportState = (*sectionResource)(nil)
)

const sectionImportFormat = "<status_page_id>/<section_id>"

// NewStatusPageSectionResource returns the mihari_status_page_section resource.
func NewStatusPageSectionResource() resource.Resource { return &sectionResource{} }

type sectionResource struct{ client *client.Client }

type sectionModel struct {
	ID           types.String `tfsdk:"id"`
	StatusPageID types.String `tfsdk:"status_page_id"`
	Title        types.String `tfsdk:"title"`
	Collapsible  types.Bool   `tfsdk:"collapsible"`
	Position     types.Int64  `tfsdk:"position"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func (r *sectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page_section"
}

func (r *sectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a section (a named group of components) of a status page. Sections are free " +
			"and unlimited. Deleting a section keeps its components: they move to the unnamed group at the bottom " +
			"of the page (their `section_id` becomes null, which Terraform reports as drift if they still reference it).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Section ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_page_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the status page. Changing it recreates the section.",
				Validators:          []validator.String{uuidValidator()},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Title of the section (1 to 255 characters, no surrounding whitespace).",
				Validators:          nameValidators(),
			},
			"collapsible": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether visitors can collapse the section. Defaults to `true`.",
			},
			"position": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Order of the section on the page (ascending; ties are broken by creation " +
					"order). When unset, the section is appended after the existing ones and its position is not " +
					"managed: reordering it in the web UI does not cause drift. Positions of other sections are never " +
					"renumbered." + framework.UIOwnedNote,
				Validators: []validator.Int64{int64validator.Between(0, maxPosition)},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *sectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *sectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg sectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	section, err := CreateSection(ctx, r.client, plan.StatusPageID.ValueString(), sectionRequest(plan, cfg))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create status page section", err)
		return
	}
	applySection(&plan, section)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	section, err := GetSection(ctx, r.client, state.StatusPageID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read status page section", err)
		return
	}
	applySection(&state, section)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, prior sectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	section, err := UpdateSection(ctx, r.client, prior.StatusPageID.ValueString(), prior.ID.ValueString(), sectionRequest(plan, cfg))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update status page section", err)
		return
	}
	applySection(&plan, section)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteSection(ctx, r.client, state.StatusPageID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete status page section", err)
	}
}

func (r *sectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	pageID, sectionID, err := splitChildImportID(req.ID, sectionImportFormat)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_page_id"), pageID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), sectionID)...)
}

func sectionRequest(plan, cfg sectionModel) SectionRequest {
	body := SectionRequest{
		Title:       client.Value(plan.Title.ValueString()),
		Collapsible: framework.OptBool(plan.Collapsible),
	}
	// Unset position: appended on create, left alone on update.
	if !cfg.Position.IsNull() {
		body.Position = framework.OptInt64(plan.Position)
	}
	return body
}

func applySection(m *sectionModel, s *Section) {
	m.ID = types.StringValue(s.ID)
	m.StatusPageID = idValue(m.StatusPageID, s.StatusPageID)
	m.Title = types.StringValue(s.Title)
	m.Collapsible = types.BoolValue(s.Collapsible)
	m.Position = types.Int64Value(s.Position)
	m.CreatedAt = types.StringValue(s.CreatedAt)
}
