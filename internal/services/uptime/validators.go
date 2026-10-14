package uptime

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	// uuidRegex only accepts the lowercase form the API answers with (Postgres
	// prints UUIDs in lowercase): an uppercase ID in the configuration would
	// come back lowercase and fail with "inconsistent result after apply".
	uuidRegex       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	githubRepoRegex = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
)

func uuidValidator() validator.String {
	return stringvalidator.RegexMatches(uuidRegex, "must be a lowercase UUID (as returned by the API and by other resources' id)")
}

// trimmedValidator rejects leading and trailing whitespace. The platform may
// trim such values on write, which Terraform would report as an inconsistent
// result after apply; rejecting them at plan time is clearer.
type trimmedValidator struct{}

func (trimmedValidator) Description(_ context.Context) string {
	return "must not start or end with whitespace"
}

func (v trimmedValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v trimmedValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if s := req.ConfigValue.ValueString(); strings.TrimSpace(s) != s {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("%q %s.", s, v.Description(ctx)))
	}
}

// ── cron ───────────────────────────────────────────────────────────────────

// cronMacros are the macros the platform's cron parser (cron-parser 4)
// understands. `@annually`, `@midnight` and `@reboot` are NOT among them.
var cronMacros = map[string]bool{
	"@yearly": true, "@monthly": true, "@weekly": true, "@daily": true, "@hourly": true,
}

// cronValidator checks the shape of a cron expression (5 fields, 6 fields
// with seconds, or a macro). Field values are validated by the API.
type cronValidator struct{}

func (cronValidator) Description(_ context.Context) string {
	return "must be a 5-field cron expression, a 6-field one (leading seconds) or one of @yearly, @monthly, @weekly, @daily, @hourly"
}

func (v cronValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v cronValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	expr := req.ConfigValue.ValueString()
	if strings.HasPrefix(expr, "@") {
		if cronMacros[expr] {
			return
		}
	} else if n := len(strings.Fields(expr)); n == 5 || n == 6 {
		if strings.TrimSpace(expr) == expr {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid cron expression",
		fmt.Sprintf("%q %s (without leading or trailing spaces, evaluated in UTC).", expr, v.Description(ctx)))
}

// ── monitor type ↔ attributes ──────────────────────────────────────────────

// typeScopedAttributes maps attributes to the only monitor type whose probe
// reads them. Setting them on another type is a configuration error: the
// value would be stored and silently ignored by the probe.
var typeScopedAttributes = []struct {
	attr    string
	forType string
	warning bool
}{
	{attr: "method", forType: "http"},
	{attr: "expected_status_code", forType: "http"},
	{attr: "keyword", forType: "http"},
	{attr: "request_body", forType: "http"},
	{attr: "request_headers", forType: "http"},
	{attr: "follow_redirects", forType: "http"},
	{attr: "dns_record_type", forType: "dns"},
	{attr: "dns_expected_value", forType: "dns"},
	// The SSL probe is the only one reading these today: on other types they
	// are accepted but have no effect, so only warn.
	{attr: "verify_ssl", forType: "ssl", warning: true},
	{attr: "ssl_expiry_threshold_days", forType: "ssl", warning: true},
}

// monitorTypeValidator rejects probe settings that do not apply to the
// configured monitor `type`.
type monitorTypeValidator struct{}

var _ resource.ConfigValidator = monitorTypeValidator{}

func (monitorTypeValidator) Description(_ context.Context) string {
	return "probe settings must match the monitor type"
}

func (v monitorTypeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (monitorTypeValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var monitorType types.String
	typeDiags := req.Config.GetAttribute(ctx, path.Root("type"), &monitorType)
	resp.Diagnostics.Append(typeDiags...)
	if typeDiags.HasError() || monitorType.IsNull() || monitorType.IsUnknown() {
		return
	}
	for _, scoped := range typeScopedAttributes {
		if scoped.forType == monitorType.ValueString() {
			continue
		}
		p := path.Root(scoped.attr)
		var value attr.Value
		diags := req.Config.GetAttribute(ctx, p, &value)
		resp.Diagnostics.Append(diags...)
		if diags.HasError() {
			return
		}
		if value == nil || value.IsNull() || value.IsUnknown() {
			continue
		}
		msg := fmt.Sprintf("%s only applies to %s monitors; this monitor has type %q.", scoped.attr, scoped.forType, monitorType.ValueString())
		if scoped.warning {
			resp.Diagnostics.AddAttributeWarning(p, "Setting has no effect for this monitor type", msg+" The value is stored but not used.")
			continue
		}
		resp.Diagnostics.AddAttributeError(p, "Setting does not apply to this monitor type", msg+" Remove it from the configuration.")
	}
}

// ── plan modifiers ─────────────────────────────────────────────────────────

// useStateWhenUnchanged keeps the prior state value of a computed attribute
// while the attribute it is derived from (e.g. `cron` for a heartbeat's
// `interval_seconds`) does not change, and lets it be recomputed otherwise.
type useStateWhenUnchanged struct{ source path.Path }

var _ planmodifier.Int64 = useStateWhenUnchanged{}

func (m useStateWhenUnchanged) Description(_ context.Context) string {
	return fmt.Sprintf("Keeps the prior value unless %s changes.", m.source)
}

func (m useStateWhenUnchanged) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m useStateWhenUnchanged) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned, prior types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, m.source, &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, m.source, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !planned.IsUnknown() && planned.Equal(prior) {
		resp.PlanValue = req.StateValue
	}
}
