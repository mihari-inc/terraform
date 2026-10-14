package telemetry

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

const (
	attrTokenRotation = "token_rotation"
	attrSignals       = "signals"

	ingestTokenPrefix = "mih_ingest_"
)

// Platforms are the values of the platform's ErrorPlatform enum.
var Platforms = []string{
	"node", "browser", "python", "go", "rust", "ruby", "java", "php",
	"dotnet", "elixir", "next", "swift", "android",
}

// Signals a telemetry source accepts (errors belong to error applications).
var Signals = []string{"logs", "metrics", "traces"}

// trimmed matches a non-empty string without leading or trailing whitespace.
// The API trims names, environments and descriptions (and stores a blank
// description as null): rejecting such values at plan time avoids a
// perpetual diff or an "inconsistent result after apply".
var trimmed = regexp.MustCompile(`^\S(?:[\s\S]*\S)?$`)

const trimmedMessage = "must not be empty and must not start or end with whitespace (the API trims it)"

func nameValidators() []validator.String {
	return []validator.String{
		stringvalidator.UTF8LengthBetween(1, 255),
		stringvalidator.RegexMatches(trimmed, trimmedMessage),
	}
}

func trimmedValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(trimmed, trimmedMessage)}
}

// ── markdown shared by both resources ──────────────────────────────────────

const (
	mdTokenRotation = "Any value. Setting or changing it rotates the ingest token **in place** on the next apply: " +
		"the API mints a new `ingest_token` and the previous one stops working immediately (`public_key` does not " +
		"change). Removing the attribute does not rotate, and it is ignored on creation (a new object already gets " +
		"a fresh token). A date or a counter works well, e.g. `token_rotation = \"2026-10\"`. Import does not read " +
		"it back: after `terraform import`, set it (or change it) to mint a token into the state — and if the " +
		"configuration already sets it when you import, the first apply after the import rotates the token " +
		"(the plan shows `ingest_token` as known after apply), so add it after the import when the current token " +
		"must keep working."
	mdIngestToken = "Plaintext ingest token (`mih_ingest_…`) sent by collectors and SDKs as " +
		"`Authorization: Bearer <token>` (or `X-Mihari-Token`). The API returns it only when the object is " +
		"created or the token rotated, so it is only known after one of those: it is **null after " +
		"`terraform import`**, and set to null on refresh when the token was rotated outside Terraform " +
		"(change `token_rotation` to mint a new one). It is stored in the Terraform state: use an encrypted backend."
	mdTokenPrefix = "First characters of the current ingest token, to recognise it without revealing it. Changes " +
		"when the token is rotated."
	mdPublicKey = "Public key of the object. **Sensitive**: it authenticates ingestion on every Mihari ingest " +
		"route (OTLP, Vector, Prometheus and Sentry), not only the Sentry-compatible one. It never changes and " +
		"cannot be rotated."
	mdSlug        = "URL-friendly identifier derived from the name at creation. It never changes, even on rename."
	mdEnvironment = "Environment label, free text (e.g. `production`, `staging`, `development`). The API defaults " +
		"it to `production` on creation. When the attribute is unset Terraform does not manage it: removing it " +
		"from the configuration keeps the current value." + framework.UIOwnedNote
	mdDescription = "Free-text description. Remove the attribute to clear it."
	mdCreatedAt   = "Creation time (RFC 3339)."
	mdDestroy     = "Destroying it deletes the object and **purges every event ingested through it** " +
		"(asynchronously); consider `lifecycle { prevent_destroy = true }`. Every argument is updated in place: " +
		"Terraform never replaces it."
)

// ── token rotation ─────────────────────────────────────────────────────────

// rotationRequested reports whether moving token_rotation from prior to
// planned asks for a token rotation: any change to a non-null value (an
// unknown value counts, conservatively). Removing the attribute does not.
func rotationRequested(planned, prior types.String) bool {
	if planned.IsNull() {
		return false
	}
	if planned.IsUnknown() {
		return true
	}
	return !planned.Equal(prior)
}

// tokenFrom maps the plaintext token of a create/rotate answer.
func tokenFrom(src *Source, diags *diag.Diagnostics, label string) types.String {
	if src.IngestToken == nil || *src.IngestToken == "" {
		diags.AddWarning("Ingest token not returned",
			"The Mihari API did not return the ingest token of the "+label+" "+src.ID+
				", so ingest_token is null. Change token_rotation to mint a new one.")
		return types.StringNull()
	}
	return types.StringValue(*src.IngestToken)
}

// reconcileToken keeps the stored plaintext token while it is still the
// current one: when the API reports a token prefix that the stored token
// does not start with, the token was rotated outside Terraform (web app,
// another tool) and the stored value no longer works, so it becomes null.
func reconcileToken(stored types.String, tokenPrefix string) types.String {
	if stored.IsNull() || stored.IsUnknown() {
		return stored
	}
	visible, ok := visibleTokenPrefix(tokenPrefix)
	if !ok || strings.HasPrefix(stored.ValueString(), visible) {
		return stored
	}
	return types.StringNull()
}

// visibleTokenPrefix extracts the leading plaintext characters of a token
// prefix as the API displays it ("mih_ingest_0123456…"): everything before
// the first ellipsis. It reports false unless that is the "mih_ingest_"
// marker followed by at least one hex digit and nothing else — any other
// shape (only the marker, a masked "mih_ingest_****") identifies no token,
// and the stored one is then kept rather than discarded on a guess.
func visibleTokenPrefix(tokenPrefix string) (string, bool) {
	visible := strings.TrimSpace(tokenPrefix)
	for _, ellipsis := range []string{"…", "..."} {
		if i := strings.Index(visible, ellipsis); i >= 0 {
			visible = visible[:i]
		}
	}
	visible = strings.TrimSpace(visible)
	if !visibleTokenPattern.MatchString(visible) {
		return "", false
	}
	return visible, true
}

// visibleTokenPattern is the readable head of an ingest token: the marker
// plus hex digits (tokens are "mih_ingest_" + 40 hex characters).
var visibleTokenPattern = regexp.MustCompile(`^` + regexp.QuoteMeta(ingestTokenPrefix) + `[0-9a-fA-F]+$`)

// importByUUID imports a telemetry source or an error application by its ID,
// refusing anything that is not a UUID with an actionable message (the API
// would answer an opaque 400 on the first read).
func importByUUID(ctx context.Context, kind Kind, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if !uuidPattern.MatchString(id) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the ID (a UUID) of the %s to import, got %q. It appears in the web app URL "+
				"and in the answer of GET %s.", kind.Label, req.ID, kind.path()))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ── plan modifiers ─────────────────────────────────────────────────────────

// keepTokenUnlessRotated plans token-derived attributes (ingest_token,
// token_prefix): unknown on create and when token_rotation asks for a
// rotation, the prior state value (null included) otherwise.
type keepTokenUnlessRotated struct{}

func (keepTokenUnlessRotated) Description(context.Context) string {
	return "Keeps the prior value unless token_rotation asks for a token rotation."
}

func (m keepTokenUnlessRotated) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepTokenUnlessRotated) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned, prior types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(attrTokenRotation), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(attrTokenRotation), &prior)...)
	if resp.Diagnostics.HasError() || rotationRequested(planned, prior) {
		return
	}
	resp.PlanValue = req.StateValue
}

// keepSetUnlessChanged plans a server-derived set (protocols): the prior
// state value while the attribute it derives from (signals) is unchanged,
// unknown otherwise.
type keepSetUnlessChanged struct{ dependency path.Path }

func (m keepSetUnlessChanged) Description(context.Context) string {
	return "Keeps the prior value while " + m.dependency.String() + " is unchanged."
}

func (m keepSetUnlessChanged) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepSetUnlessChanged) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned, prior types.Set
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, m.dependency, &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, m.dependency, &prior)...)
	if resp.Diagnostics.HasError() || planned.IsUnknown() || !planned.Equal(prior) {
		return
	}
	resp.PlanValue = req.StateValue
}
