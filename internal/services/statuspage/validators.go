package statuspage

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

// Values shared by the schemas and their validators.
var (
	// dnsLabelRE is the slug/subdomain rule of the API: one lowercase DNS
	// label (it becomes `<label>.status.<root>`).
	dnsLabelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	localeRE   = regexp.MustCompile(`^[a-zA-Z0-9-]{2,10}$`)
	// uuidRE is what the API's ParseUUIDPipe / @IsUUID accept (any case; the
	// API answers lower case and idValue keeps the configured spelling).
	uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	themes           = []string{"light", "dark", "system"}
	historyWindows   = []int64{7, 30, 90}
	announcementLvls = []string{"info", "warning", "critical"}
	componentStatus  = []string{"operational", "degraded", "partial_outage", "major_outage", "maintenance"}
)

const (
	defaultTheme         = "system"
	defaultHistoryWindow = 90
	defaultAnnounceLevel = "info"
	maxNameLength        = 255
	// maxPosition is the upper bound of the API's int4 position columns.
	maxPosition = 2147483647
)

// nameValidators validates a page name, section title or component name:
// 1 to 255 characters (not bytes, as the API counts) without surrounding
// whitespace.
func nameValidators() []validator.String {
	return []validator.String{
		stringvalidator.UTF8LengthBetween(1, maxNameLength),
		trimmedValidator{},
	}
}

func uuidValidator() validator.String {
	return stringvalidator.RegexMatches(uuidRE, "must be a UUID")
}

// splitChildImportID parses "<status_page_id>/<child_id>" (two UUIDs, any
// case) and returns them in lower case, the spelling of the API and so of
// every mihari_status_page.<name>.id reference: an upper-case page ID kept
// from the import would force the replacement of the imported object.
func splitChildImportID(id, format string) (pageID, childID string, err error) {
	parts, err := framework.SplitImportID(id, 2, format)
	if err != nil {
		return "", "", err
	}
	for _, p := range parts {
		if !uuidRE.MatchString(p) {
			return "", "", fmt.Errorf("expected an import ID of the form %s where both parts are UUIDs, got %q", format, id)
		}
	}
	return strings.ToLower(parts[0]), strings.ToLower(parts[1]), nil
}

func dnsLabelValidator(attr string) validator.String {
	return stringvalidator.RegexMatches(dnsLabelRE,
		attr+" must be a DNS label: 1 to 63 lowercase letters, digits or dashes, not starting or ending with a dash")
}

func localeValidator() validator.String {
	return stringvalidator.RegexMatches(localeRE, "must be a locale code such as `en`, `fr` or `pt-BR` (2 to 10 letters, digits or dashes)")
}

// nonEmpty rejects "" on nullable text attributes: the API stores "" as
// null, so an empty string would never converge. Omit the attribute instead.
func nonEmpty() validator.String {
	return stringvalidator.LengthAtLeast(1)
}

// isTrimSpace is the set of characters JavaScript's String#trim removes
// (Unicode white space, line terminators and the BOM).
func isTrimSpace(r rune) bool {
	return unicode.IsSpace(r) || r == '\uFEFF'
}

// trimmedValidator rejects surrounding whitespace, which the API trims from
// names and titles: the stored value would never match the configuration.
type trimmedValidator struct{}

var _ validator.String = trimmedValidator{}

func (trimmedValidator) Description(context.Context) string {
	return "value must not start or end with whitespace"
}

func (v trimmedValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (trimmedValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if strings.TrimFunc(value, isTrimSpace) != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Surrounding whitespace",
			fmt.Sprintf("%q starts or ends with whitespace, which the API trims: remove it (for example with trimspace()).", value))
	}
}

// ipOrCIDRValidator accepts an IPv4/IPv6 address or CIDR block.
type ipOrCIDRValidator struct{}

var _ validator.String = ipOrCIDRValidator{}

func (ipOrCIDRValidator) Description(context.Context) string {
	return "value must be an IPv4/IPv6 address or CIDR block"
}

func (v ipOrCIDRValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (ipOrCIDRValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if _, ok := canonicalIP(value); ok {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address or CIDR block",
		fmt.Sprintf("%q is not an IPv4/IPv6 address (e.g. 203.0.113.7) or CIDR block (e.g. 10.0.0.0/8).", value))
}

// canonicalIP returns a comparison key for an address or CIDR block, so a
// server that normalises the spelling (case, zero compression, host bits)
// does not cause a perpetual diff. Zoned IPv6 addresses are refused: they
// are meaningless for a visitor allow-list.
func canonicalIP(s string) (string, bool) {
	if s != strings.TrimSpace(s) || s == "" {
		return "", false
	}
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return "", false
		}
		return p.Masked().String(), true
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return "", false
	}
	return a.String(), true
}

// preferSpelling returns the API values, replacing a value by the
// configured/prior spelling it is semantically equal to (same address or
// block) when the API did not return that spelling verbatim — so a server
// that canonicalises entries never fights the configuration. Each known
// spelling is used at most once and the result never holds duplicates.
func preferSpelling(known, api []string) []string {
	returned := make(map[string]bool, len(api))
	for _, v := range api {
		returned[v] = true
	}
	isKnown := make(map[string]bool, len(known))
	// Known spellings the API did not echo, by canonical key.
	byKey := make(map[string]string, len(known))
	for _, k := range known {
		isKnown[k] = true
		if returned[k] {
			continue
		}
		if key, ok := canonicalIP(k); ok {
			if _, taken := byKey[key]; !taken {
				byKey[key] = k
			}
		}
	}

	out := make([]string, 0, len(api))
	seen := make(map[string]bool, len(api))
	for _, v := range api {
		value := v
		if key, ok := canonicalIP(v); ok && !isKnown[v] {
			if spelled, found := byKey[key]; found {
				value = spelled
				delete(byKey, key)
			}
		}
		if seen[value] {
			value = v
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
