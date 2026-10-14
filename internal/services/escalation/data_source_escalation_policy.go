package escalation

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ datasource.DataSourceWithConfigure        = (*policyDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*policyDataSource)(nil)
)

// NewEscalationPolicyDataSource returns the mihari_escalation_policy data source.
func NewEscalationPolicyDataSource() datasource.DataSource { return &policyDataSource{} }

type policyDataSource struct{ client *client.Client }

type policyDataModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Steps       types.List   `tfsdk:"steps"`
	UsedBy      types.Object `tfsdk:"used_by"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

var usedByAttrTypes = map[string]attr.Type{
	"monitors":    types.Int64Type,
	"heartbeats":  types.Int64Type,
	"alert_rules": types.Int64Type,
}

func (d *policyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_escalation_policy"
}

func (d *policyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads an escalation policy by `id` or by `name` (exactly one). Policy names are not unique: " +
			"a `name` matching no policy or several policies is an error — use `id` in that case.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Escalation policy ID. Exactly one of `id` and `name` must be set.",
				Validators:          []validator.String{uuidValidator()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exact name of the policy. Exactly one of `id` and `name` must be set.",
				Validators:          nameValidators(),
			},
			"description": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Description, null when none.",
			},
			"steps": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Escalation steps, in ladder order (empty when the policy pages nobody).",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"delay_minutes": schema.Int64Attribute{
						Computed:            true,
						MarkdownDescription: "Minutes to wait after the previous step before paging this one.",
					},
					"methods": schema.SetAttribute{
						Computed:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "Paging methods: `call`, `sms`, `email`, `push`.",
					},
					"channel_ids": schema.SetAttribute{
						Computed:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "Notification channel IDs the step posts to.",
					},
					"targets": schema.ListNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Who the step pages.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"type": schema.StringAttribute{
								Computed:            true,
								MarkdownDescription: "`user`, `schedule` or `everyone`.",
							},
							"id": schema.StringAttribute{
								Computed:            true,
								MarkdownDescription: "User ID (`user`) or on-call schedule ID (`schedule`); null for `everyone`.",
							},
							"label": schema.StringAttribute{
								Computed:            true,
								MarkdownDescription: "Display name resolved when the policy was last written.",
							},
						}},
					},
				}},
			},
			"used_by": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "How many objects page through this policy.",
				Attributes: map[string]schema.Attribute{
					"monitors":    schema.Int64Attribute{Computed: true, MarkdownDescription: "Uptime monitors."},
					"heartbeats":  schema.Int64Attribute{Computed: true, MarkdownDescription: "Heartbeats."},
					"alert_rules": schema.Int64Attribute{Computed: true, MarkdownDescription: "Telemetry alert rules."},
				},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation time (RFC 3339).",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Last modification time (RFC 3339).",
			},
		},
	}
}

func (d *policyDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *policyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *policyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg policyDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var policy *EscalationPolicy
	if !cfg.ID.IsNull() {
		p, err := GetEscalationPolicy(ctx, d.client, cfg.ID.ValueString())
		if err != nil {
			if client.IsNotFound(err) {
				resp.Diagnostics.AddAttributeError(path.Root("id"), "Escalation policy not found",
					fmt.Sprintf("No escalation policy with ID %q exists in the organization.", cfg.ID.ValueString()))
				return
			}
			framework.AddAPIError(&resp.Diagnostics, "read escalation policy", err)
			return
		}
		policy = p
	} else {
		policy = d.findByName(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
		if policy == nil {
			return
		}
	}

	steps, diags := flattenSteps(policy.OrderedSteps())
	resp.Diagnostics.Append(diags...)
	usedBy, diags := types.ObjectValue(usedByAttrTypes, map[string]attr.Value{
		"monitors":    types.Int64Value(policy.UsedBy.Monitors),
		"heartbeats":  types.Int64Value(policy.UsedBy.Heartbeats),
		"alert_rules": types.Int64Value(policy.UsedBy.AlertRules),
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &policyDataModel{
		ID:          types.StringValue(policy.ID),
		Name:        types.StringValue(policy.Name),
		Description: framework.StringPtr(policy.Description),
		Steps:       steps,
		UsedBy:      usedBy,
		CreatedAt:   types.StringValue(policy.CreatedAt),
		UpdatedAt:   types.StringValue(policy.UpdatedAt),
	})...)
}

// findByName returns the only policy named name, or nil with a diagnostic.
func (d *policyDataSource) findByName(ctx context.Context, name string, diags *diag.Diagnostics) *EscalationPolicy {
	policies, err := ListEscalationPolicies(ctx, d.client, name)
	if err != nil {
		framework.AddAPIError(diags, "list escalation policies", err)
		return nil
	}
	var matches []EscalationPolicy
	for _, p := range policies {
		if p.Name == name { // the API filters already; keep exact-match semantics regardless
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		diags.AddAttributeError(path.Root("name"), "Escalation policy not found",
			fmt.Sprintf("No escalation policy is named %q.", name))
		return nil
	case 1:
		return &matches[0]
	default:
		ids := make([]string, 0, len(matches))
		for _, p := range matches {
			ids = append(ids, p.ID)
		}
		diags.AddAttributeError(path.Root("name"), "Several escalation policies match",
			fmt.Sprintf("%d escalation policies are named %q (IDs: %s). Names are not unique: look the policy up by id instead.",
				len(matches), name, strings.Join(ids, ", ")))
		return nil
	}
}
