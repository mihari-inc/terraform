package organization

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var _ datasource.DataSourceWithConfigure = (*membersDataSource)(nil)

// NewMembersDataSource returns the mihari_members data source.
func NewMembersDataSource() datasource.DataSource { return &membersDataSource{} }

type membersDataSource struct{ client *client.Client }

type membersModel struct {
	Role    types.String `tfsdk:"role"`
	Status  types.String `tfsdk:"status"`
	Members types.List   `tfsdk:"members"`
}

var memberObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":      types.StringType,
	"user_id": types.StringType,
	"email":   types.StringType,
	"name":    types.StringType,
	"role":    types.StringType,
	"status":  types.StringType,
}}

func (d *membersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_members"
}

func (d *membersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the members of the organization, optionally filtered by role and status.",
		Attributes: map[string]schema.Attribute{
			"role": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only members with this role: `owner`, `admin`, `responder` or `viewer`.",
				Validators:          []validator.String{stringvalidator.OneOf("owner", "admin", "responder", "viewer")},
			},
			"status": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only members with this status: `active` or `invited`.",
				Validators:          []validator.String{stringvalidator.OneOf("active", "invited")},
			},
			"members": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Matching members, ordered by email.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":      schema.StringAttribute{Computed: true, MarkdownDescription: "Membership ID."},
					"user_id": schema.StringAttribute{Computed: true, MarkdownDescription: "User account ID (null while invited)."},
					"email":   schema.StringAttribute{Computed: true, MarkdownDescription: "Email."},
					"name":    schema.StringAttribute{Computed: true, MarkdownDescription: "Display name (null while invited)."},
					"role":    schema.StringAttribute{Computed: true, MarkdownDescription: "Role."},
					"status":  schema.StringAttribute{Computed: true, MarkdownDescription: "`active` or `invited`."},
				}},
			},
		},
	}
}

func (d *membersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *membersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg membersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	members, err := ListMembers(ctx, d.client, "")
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list members", err)
		return
	}

	elems := make([]attr.Value, 0, len(members))
	for _, m := range members {
		if !cfg.Role.IsNull() && m.Role != cfg.Role.ValueString() {
			continue
		}
		if !cfg.Status.IsNull() && m.Status != cfg.Status.ValueString() {
			continue
		}
		obj, diags := types.ObjectValue(memberObjectType.AttrTypes, map[string]attr.Value{
			"id":      types.StringValue(m.ID),
			"user_id": framework.StringPtr(m.UserID),
			"email":   types.StringValue(m.Email),
			"name":    framework.StringPtr(m.Name),
			"role":    types.StringValue(m.Role),
			"status":  types.StringValue(m.Status),
		})
		resp.Diagnostics.Append(diags...)
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(memberObjectType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Members = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
