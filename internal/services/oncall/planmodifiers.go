package oncall

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// shiftMinutesModifier plans the value the API derives when shift_minutes is
// not configured: 1440 for a daily rotation, null for a weekly one. The plan
// is then exact instead of "(known after apply)".
type shiftMinutesModifier struct{}

func (shiftMinutesModifier) Description(context.Context) string {
	return "Plans 1440 for a daily rotation and null for a weekly one when shift_minutes is not configured."
}

func (m shiftMinutesModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (shiftMinutesModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var rotation types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotation_type"), &rotation)...)
	if resp.Diagnostics.HasError() || rotation.IsNull() || rotation.IsUnknown() {
		return
	}
	switch rotation.ValueString() {
	case RotationDaily:
		resp.PlanValue = types.Int64Value(DailyShiftMinutes)
	case RotationWeekly:
		resp.PlanValue = types.Int64Null()
	}
}

// handoffTimeModifier keeps handoff_time from state while neither the start
// instant nor the time zone changes (it is derived from both). Respelling
// start with another offset for the same instant keeps it known.
type handoffTimeModifier struct{}

func (handoffTimeModifier) Description(context.Context) string {
	return "Keeps the prior value unless start (as an instant) or timezone changes."
}

func (m handoffTimeModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (handoffTimeModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planStart, stateStart, planTZ, stateTZ types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("start"), &planStart)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("start"), &stateStart)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("timezone"), &planTZ)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("timezone"), &stateTZ)...)
	if resp.Diagnostics.HasError() || planTZ.IsUnknown() || stateTZ.IsNull() {
		return
	}
	if sameStart(planStart, stateStart) && strings.EqualFold(planTZ.ValueString(), stateTZ.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

// participantNamesModifier keeps participant_names from state while the
// participants list is unchanged.
type participantNamesModifier struct{}

func (participantNamesModifier) Description(context.Context) string {
	return "Keeps the prior value unless participants changes."
}

func (m participantNamesModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (participantNamesModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned, prior types.List
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("participants"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("participants"), &prior)...)
	if resp.Diagnostics.HasError() || planned.IsUnknown() || planned.IsNull() || prior.IsNull() {
		return
	}
	var a, b []types.String
	resp.Diagnostics.Append(planned.ElementsAs(ctx, &a, false)...)
	resp.Diagnostics.Append(prior.ElementsAs(ctx, &b, false)...)
	if resp.Diagnostics.HasError() || len(a) != len(b) {
		return
	}
	for i := range a {
		if a[i].IsUnknown() || !strings.EqualFold(a[i].ValueString(), b[i].ValueString()) {
			return
		}
	}
	resp.PlanValue = req.StateValue
}
