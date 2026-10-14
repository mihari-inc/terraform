package oncall

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// wireTimeLayout is how the API writes instants (`Date#toJSON`).
const wireTimeLayout = "2006-01-02T15:04:05.000Z07:00"

// parseStart parses an RFC 3339 timestamp with an explicit offset or Z.
func parseStart(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
}

// toWireInstant converts a configured `start` to the API's canonical UTC
// form, so the API never has to interpret an offset spelling.
func toWireInstant(s string) (string, error) {
	t, err := parseStart(s)
	if err != nil {
		return "", err
	}
	return t.UTC().Format(wireTimeLayout), nil
}

// loadZone resolves an IANA zone, falling back to UTC for anything the
// embedded database does not know (the API validated it with Intl).
func loadZone(tz string) *time.Location {
	if tz == "" || tz == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// renderStart writes an instant as RFC 3339 in the schedule's time zone —
// the spelling a configuration most likely uses ("2026-01-05T09:00:00+01:00"
// for Europe/Paris, "…Z" for UTC), so an import matches it exactly.
func renderStart(at time.Time, tz string) string {
	return at.In(loadZone(tz)).Format(time.RFC3339Nano)
}

// startFromAPI is the semantic equality of `start`: the prior value (plan on
// create/update, state on refresh) is kept when it denotes the same instant as
// the API's anchorDate, whatever its offset spelling; otherwise the API
// instant is rendered in the schedule's time zone.
func startFromAPI(prior types.String, anchorDate, tz string) (types.String, error) {
	at, err := parseStart(anchorDate)
	if err != nil {
		return types.StringNull(), fmt.Errorf("the API returned an unparsable anchorDate %q: %w", anchorDate, err)
	}
	if sameInstant(prior, at) {
		return prior, nil
	}
	return types.StringValue(renderStart(at, tz)), nil
}

func sameInstant(v types.String, at time.Time) bool {
	if v.IsNull() || v.IsUnknown() {
		return false
	}
	t, err := parseStart(v.ValueString())
	return err == nil && t.Equal(at)
}

// sameStart reports whether two known `start` values denote the same instant.
func sameStart(a, b types.String) bool {
	if b.IsNull() || b.IsUnknown() {
		return false
	}
	t, err := parseStart(b.ValueString())
	return err == nil && sameInstant(a, t)
}

// keepSpellingFold keeps the prior spelling of a case-insensitive identifier
// (an IANA zone such as "europe/paris") when the API canonicalized its case.
func keepSpellingFold(prior types.String, apiValue string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.EqualFold(prior.ValueString(), apiValue) {
		return prior
	}
	return types.StringValue(apiValue)
}

// ── validators ─────────────────────────────────────────────────────────────

// startValidator accepts RFC 3339 timestamps with an offset (or Z) and at most
// millisecond precision (the API stores milliseconds; finer digits would be
// truncated and the instant would no longer match the configuration).
type startValidator struct{}

func (startValidator) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp with an offset, at most millisecond precision"
}

func (v startValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (startValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || raw != strings.TrimSpace(raw) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid start",
			fmt.Sprintf("%q is not an RFC 3339 timestamp. Write the first hand-off with its UTC offset, "+
				"e.g. \"2026-01-05T09:00:00+01:00\" or \"2026-01-05T08:00:00Z\".", raw))
		return
	}
	if t.Nanosecond()%int(time.Millisecond) != 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid start",
			fmt.Sprintf("%q has sub-millisecond digits; the API stores milliseconds. Remove the extra digits.", raw))
	}
}

// timezoneValidator accepts IANA zone names.
type timezoneValidator struct{}

func (timezoneValidator) Description(context.Context) string {
	return "value must be an IANA time zone name such as Europe/Paris or UTC"
}

func (v timezoneValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (timezoneValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	tz := req.ConfigValue.ValueString()
	if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" || strings.TrimSpace(tz) != tz {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timezone",
			fmt.Sprintf("%q is not an IANA time zone name. Use a name such as \"Europe/Paris\", \"America/New_York\" or \"UTC\".", tz))
	}
}
