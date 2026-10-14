package organization

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var _ datasource.DataSourceWithConfigure = (*memberDataSource)(nil)

// NewMemberDataSource returns the mihari_member data source.
func NewMemberDataSource() datasource.DataSource { return &memberDataSource{} }

type memberDataSource struct{ client *client.Client }

type memberModel struct {
	Email  types.String `tfsdk:"email"`
	ID     types.String `tfsdk:"id"`
	UserID types.String `tfsdk:"user_id"`
	Name   types.String `tfsdk:"name"`
	Role   types.String `tfsdk:"role"`
	Status types.String `tfsdk:"status"`
}

func (d *memberDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_member"
}

func (d *memberDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a member of the organization by email. Use `user_id` — not `id` — as an " +
			"escalation policy `user` target or an on-call schedule participant.",
		Attributes: map[string]schema.Attribute{
			"email": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Email of the member (case-insensitive).",
			},
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Membership ID.",
			},
			"user_id": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "ID of the member's user account — the ID escalation targets and on-call " +
					"participants reference. Null while an invitation is pending.",
			},
			"name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Display name. Null while an invitation is pending.",
			},
			"role": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "One of `owner`, `admin`, `responder`, `viewer`.",
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`active`, or `invited` while the invitation is pending.",
			},
		},
	}
}

func (d *memberDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *memberDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg memberModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	email := strings.ToLower(strings.TrimSpace(cfg.Email.ValueString()))
	members, err := ListMembers(ctx, d.client, email)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list members", err)
		return
	}

	var found *Member
	for i := range members {
		if strings.EqualFold(members[i].Email, email) {
			found = &members[i]
			break
		}
	}
	if found == nil {
		resp.Diagnostics.AddError("Member not found",
			fmt.Sprintf("No member of the organization has the email %q.", cfg.Email.ValueString()))
		return
	}

	cfg.ID = types.StringValue(found.ID)
	cfg.UserID = framework.StringPtr(found.UserID)
	cfg.Name = framework.StringPtr(found.Name)
	cfg.Role = types.StringValue(found.Role)
	cfg.Status = types.StringValue(found.Status)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
