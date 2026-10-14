package statuspage

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// defaultLocale is the server default of default_locale / locales.
const defaultLocale = "en"

// The API refuses (400) a page whose `locales` do not contain its
// `default_locale`, checked on the MERGED state (stored values plus the
// request). Both attributes are Optional+Computed and only sent when set, so
// the merged state is what the plan holds: check it there, at plan time,
// instead of failing half-way through an apply.

// ValidateConfig catches the mismatch when both attributes are configured.
func (r *statusPageResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var def types.String
	var locales types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("default_locale"), &def)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("locales"), &locales)...)
	if resp.Diagnostics.HasError() || def.IsNull() || def.IsUnknown() {
		return
	}
	checkLocales(def.ValueString(), locales, "default_locale", &resp.Diagnostics)
}

// ModifyPlan catches it when only one of them is configured: the other one
// is the current value (update) or the server default `en` (create). An
// unconfigured default_locale is planned as unknown on an update (the web UI
// may change it before the apply), so the current value is read from the
// prior state.
func (r *statusPageResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var configDefault types.String
	var locales types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("default_locale"), &configDefault)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("locales"), &locales)...)
	if resp.Diagnostics.HasError() || !configDefault.IsNull() {
		return // configured: ValidateConfig has checked it (or it is unknown)
	}
	if req.State.Raw.IsNull() {
		checkLocales(defaultLocale, locales, "the server default default_locale", &resp.Diagnostics)
		return
	}
	var currentDefault types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("default_locale"), &currentDefault)...)
	if resp.Diagnostics.HasError() || currentDefault.IsNull() || currentDefault.IsUnknown() {
		return
	}
	checkLocales(currentDefault.ValueString(), locales, "the current default_locale", &resp.Diagnostics)
}

// checkLocales reports an error when the known list locales lacks def.
func checkLocales(def string, locales types.List, what string, diags *diag.Diagnostics) {
	if locales.IsNull() || locales.IsUnknown() {
		return
	}
	for _, el := range locales.Elements() {
		s, ok := el.(types.String)
		if !ok || s.IsUnknown() {
			return
		}
		if s.ValueString() == def {
			return
		}
	}
	diags.AddAttributeError(path.Root("locales"), "Default locale missing from locales",
		"locales must contain "+what+" ("+def+"): add it to locales, or set default_locale to one of them.")
}
