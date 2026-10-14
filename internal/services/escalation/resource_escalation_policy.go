package escalation

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure      = (*policyResource)(nil)
	_ resource.ResourceWithImportState    = (*policyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*policyResource)(nil)
)

// NewEscalationPolicyResource returns the mihari_escalation_policy resource.
func NewEscalationPolicyResource() resource.Resource { return &policyResource{} }

type policyResource struct{ client *client.Client }

type policyModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Steps       types.List   `tfsdk:"steps"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (r *policyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_escalation_policy"
}

func (r *policyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an escalation policy: the ladder of steps Mihari pages when a monitor, heartbeat or " +
			"telemetry alert rule attached to it (`escalation_policy_id`) fails.\n\n" +
			"The ladder runs **once**, step by step, until someone acknowledges the incident; each step's " +
			"`delay_minutes` counts from the previous step. Routing is explicit: a step pages only the `methods` and " +
			"`channel_ids` it lists.\n\n" +
			"**Plan and billing.** The Free plan allows one escalation policy. The `call` and `sms` methods require the " +
			"Platform plan, and every distinct responder a `call`/`sms` step can reach is billed per month (adding " +
			"them — especially with an `everyone` target — changes the invoice).\n\n" +
			"**Operational notes.** Applying a change while an incident is open changes the live paging (queued steps " +
			"are re-read by position). Destroying a policy detaches every monitor, heartbeat and alert rule using it " +
			"(they stop paging) and erases the paging history of past incidents. No attribute forces a replacement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Escalation policy ID (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Name of the policy, 1 to 255 characters, without leading or trailing whitespace. " +
					"Names are not unique: the `mihari_escalation_policy` data source fails when a name matches several policies.",
				Validators: nameValidators(),
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Free-text description, 1 to 2000 characters. Leave unset for none.",
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, maxDescLength)},
			},
			"steps": schema.ListNestedAttribute{
				Optional: true,
				MarkdownDescription: "Ordered escalation steps, at most 20. The position in the list is the step order: " +
					"inserting a step in the middle shows as an in-place change of every later step. Every update sends " +
					"(and replaces) all the steps. Leave unset for a policy that pages nobody.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(maxSteps),
					listvalidator.NoNullValues(),
				},
				NestedObject: schema.NestedAttributeObject{Attributes: stepResourceAttributes()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation time (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func stepResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"delay_minutes": schema.Int64Attribute{
			Optional: true,
			Computed: true,
			Default:  int64default.StaticInt64(0),
			MarkdownDescription: "Minutes to wait after the previous step (after the incident opens, for the first step) " +
				"before paging this step: delays add up along the ladder. 0 to 10080 (7 days). Defaults to `0`.",
			Validators: []validator.Int64{int64validator.Between(0, maxDelayMinutes)},
		},
		"methods": schema.SetAttribute{
			ElementType: types.StringType,
			Optional:    true,
			Computed:    true,
			Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			MarkdownDescription: "How the step's targets are paged: any of `call`, `sms`, `email`, `push`. Defaults to " +
				"`[]`: the step pages no person (only its channels). `call` and `sms` require the Platform plan and " +
				"are billed per responder they can reach.",
			Validators: []validator.Set{
				setvalidator.NoNullValues(),
				setvalidator.ValueStringsAre(stringvalidator.OneOf(notificationMethods...)),
			},
		},
		"channel_ids": schema.SetAttribute{
			ElementType: types.StringType,
			Optional:    true,
			Computed:    true,
			Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			MarkdownDescription: "IDs of the notification channels (`mihari_notification_channel`) the step also posts " +
				"to. Defaults to `[]`: no channel (routing is explicit, there is no \"all channels\" fallback). A " +
				"deleted channel silently disappears from the step and shows as drift. Disabled channels stay listed " +
				"but are skipped.",
			Validators: []validator.Set{
				setvalidator.NoNullValues(),
				setvalidator.ValueStringsAre(uuidValidator()),
			},
		},
		"targets": schema.ListNestedAttribute{
			Required: true,
			MarkdownDescription: "Who the step pages, 1 to 50 targets. Recipients reached by several targets are paged " +
				"once.",
			Validators: []validator.List{
				listvalidator.SizeBetween(1, maxTargets),
				listvalidator.NoNullValues(),
			},
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"type": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "`user` (one member), `schedule` (whoever is on call in an on-call schedule) " +
						"or `everyone` (every active owner, admin and responder).",
					Validators: []validator.String{stringvalidator.OneOf(TargetUser, TargetSchedule, TargetEveryone)},
				},
				"id": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Required for `user` and `schedule`, must be unset for `everyone`. For `user`: " +
						"the member's **`user_id`** (from the `mihari_member` data source — not the membership `id`). " +
						"For `schedule`: the `mihari_on_call_schedule` ID. A member who leaves the organization is " +
						"removed from every step server-side, which shows as drift.",
					Validators: []validator.String{uuidValidator()},
				},
				"label": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Display name resolved by the API when the policy is written: the member's " +
						"name (or email), the schedule name, or `Everyone on-call`. Shown as known after apply whenever " +
						"the policy changes.",
				},
			}},
		},
	}
}

// ValidateConfig enforces the target id rule the API also enforces: an id is
// required for `user`/`schedule` targets and forbidden for `everyone`.
func (r *policyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var steps types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("steps"), &steps)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateTargets(steps)...)
}

// validateTargets checks every target of steps. Unknown values (plan time)
// are skipped; the check runs again on the plan at apply time, when every
// value is known, before anything is sent to the API.
func validateTargets(steps types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	if steps.IsNull() || steps.IsUnknown() {
		return diags
	}
	for i, elem := range steps.Elements() {
		step, ok := elem.(types.Object)
		if !ok || step.IsNull() || step.IsUnknown() {
			continue
		}
		targets, ok := step.Attributes()["targets"].(types.List)
		if !ok || targets.IsNull() || targets.IsUnknown() {
			continue
		}
		for j, telem := range targets.Elements() {
			target, ok := telem.(types.Object)
			if !ok || target.IsNull() || target.IsUnknown() {
				continue
			}
			attrs := target.Attributes()
			typ, _ := attrs["type"].(types.String)
			id, _ := attrs["id"].(types.String)
			if typ.IsNull() || typ.IsUnknown() {
				continue
			}
			at := path.Root("steps").AtListIndex(i).AtName("targets").AtListIndex(j).AtName("id")
			switch typ.ValueString() {
			case TargetUser, TargetSchedule:
				if id.IsNull() {
					diags.AddAttributeError(at, "Missing target id", fmt.Sprintf(
						"A %q target needs an id: the member's user_id (data source mihari_member) for \"user\", "+
							"the on-call schedule ID for \"schedule\".", typ.ValueString()))
				}
			case TargetEveryone:
				if !id.IsNull() && !id.IsUnknown() {
					diags.AddAttributeError(at, "Unexpected target id",
						"An \"everyone\" target pages every active owner, admin and responder: remove its id.")
				}
			}
		}
	}
	return diags
}

func (r *policyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *policyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan policyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := expandPolicy(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := CreateEscalationPolicy(ctx, r.client, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create escalation policy", err)
		return
	}
	r.setState(ctx, plan.Steps, policy, &resp.State, &resp.Diagnostics)
}

func (r *policyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state policyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := GetEscalationPolicy(ctx, r.client, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		framework.AddAPIError(&resp.Diagnostics, "read escalation policy", err)
		return
	}
	r.setState(ctx, state.Steps, policy, &resp.State, &resp.Diagnostics)
}

func (r *policyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state policyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := expandPolicy(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := UpdateEscalationPolicy(ctx, r.client, state.ID.ValueString(), body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update escalation policy", err)
		return
	}
	r.setState(ctx, plan.Steps, policy, &resp.State, &resp.Diagnostics)
}

func (r *policyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state policyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := DeleteEscalationPolicy(ctx, r.client, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete escalation policy", err)
	}
}

func (r *policyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !uuidRE.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the escalation policy ID (a lower-case UUID), got %q.", req.ID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// expandPolicy builds the full request body (create and every update).
func expandPolicy(ctx context.Context, plan policyModel) (PolicyRequest, diag.Diagnostics) {
	diags := validateTargets(plan.Steps)
	if diags.HasError() {
		return PolicyRequest{}, diags
	}
	steps, d := expandSteps(ctx, plan.Steps)
	diags.Append(d...)
	return PolicyRequest{
		Name:        plan.Name.ValueString(),
		Description: framework.NullableString(plan.Description),
		Steps:       steps,
	}, diags
}

// stateSetter is the part of tfsdk.State used by setState.
type stateSetter interface {
	Set(ctx context.Context, val any) diag.Diagnostics
}

// setState writes the API answer to the state. priorSteps (plan or prior
// state) decides whether an empty ladder is stored as null or [].
func (r *policyResource) setState(ctx context.Context, priorSteps types.List, p *EscalationPolicy, st stateSetter, diags *diag.Diagnostics) {
	steps, d := stepsForState(priorSteps, p.OrderedSteps())
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	diags.Append(st.Set(ctx, &policyModel{
		ID:          types.StringValue(p.ID),
		Name:        types.StringValue(p.Name),
		Description: framework.StringPtr(p.Description),
		Steps:       steps,
		CreatedAt:   types.StringValue(p.CreatedAt),
	})...)
}
