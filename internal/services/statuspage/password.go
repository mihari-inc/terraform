package statuspage

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The page password is write-only: Terraform never stores it, so whether to
// send it is decided from `password_wo_version` (prior state vs plan) and the
// `password_protected` flag the API reports:
//
//	prior version | planned version | API protected | action
//	------------- | --------------- | ------------- | ----------------------------------------------
//	null          | null            | any           | none (password not managed by Terraform)
//	v             | null            | any           | clear: send password ""
//	null / v      | w (≠ prior)     | any           | set: send password_wo
//	v             | v               | true          | none
//	v             | v               | false         | set again (removed outside Terraform: drift)
type passwordAction int

const (
	passwordKeep passwordAction = iota
	passwordSet
	passwordClear
)

func decidePassword(priorVersion, plannedVersion types.Int64, priorProtected types.Bool) passwordAction {
	switch {
	case plannedVersion.IsNull() && priorVersion.IsNull():
		return passwordKeep
	case plannedVersion.IsNull():
		return passwordClear
	case priorVersion.IsNull() || plannedVersion.IsUnknown() || !plannedVersion.Equal(priorVersion):
		return passwordSet
	case !priorProtected.IsNull() && !priorProtected.IsUnknown() && !priorProtected.ValueBool():
		return passwordSet
	default:
		return passwordKeep
	}
}

// passwordProtectedModifier plans `password_protected` from decidePassword,
// so the plan shows exactly what the apply will do — including the drift
// correction (false → true) when the password was removed in the web UI
// while Terraform manages it.
type passwordProtectedModifier struct{}

var _ planmodifier.Bool = passwordProtectedModifier{}

func (passwordProtectedModifier) Description(context.Context) string {
	return "Plans password_protected from password_wo_version changes."
}

func (m passwordProtectedModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (passwordProtectedModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	// Create (left unknown: the API answers) and destroy need nothing.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var priorVersion, plannedVersion types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("password_wo_version"), &priorVersion)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("password_wo_version"), &plannedVersion)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plannedVersion.IsUnknown() {
		resp.PlanValue = types.BoolUnknown()
		return
	}
	switch decidePassword(priorVersion, plannedVersion, req.StateValue) {
	case passwordSet:
		resp.PlanValue = types.BoolValue(true)
	case passwordClear:
		resp.PlanValue = types.BoolValue(false)
	default:
		resp.PlanValue = req.StateValue
	}
}
