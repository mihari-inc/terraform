package notification

import (
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// channelModel is the Terraform shape shared by the resource and the data
// source (same attribute names).
type channelModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	Email           types.String `tfsdk:"email"`
	URL             types.String `tfsdk:"url"`
	SlackWebhookURL types.String `tfsdk:"slack_webhook_url"`
	CreatedAt       types.String `tfsdk:"created_at"`
}

// Terraform attribute carrying the destination of each channel type.
const (
	attrEmail           = "email"
	attrURL             = "url"
	attrSlackWebhookURL = "slack_webhook_url"
)

// destinationAttributes lists the type-specific attributes, in schema order.
var destinationAttributes = []string{attrEmail, attrURL, attrSlackWebhookURL}

// destinationByType maps a channel type to the attribute that must be set.
var destinationByType = map[string]string{
	TypeEmail:   attrEmail,
	TypeWebhook: attrURL,
	TypeSlack:   attrSlackWebhookURL,
}

// typeByDestination is the inverse of destinationByType.
var typeByDestination = map[string]string{
	attrEmail:           TypeEmail,
	attrURL:             TypeWebhook,
	attrSlackWebhookURL: TypeSlack,
}

// configFor builds the API `config` of m: only the key of m's type, so a
// stray attribute can never reach the API (which would answer 400).
func configFor(m channelModel) ChannelConfig {
	switch m.Type.ValueString() {
	case TypeEmail:
		return ChannelConfig{To: valuePtr(m.Email)}
	case TypeWebhook:
		return ChannelConfig{URL: valuePtr(m.URL)}
	case TypeSlack:
		return ChannelConfig{WebhookURL: valuePtr(m.SlackWebhookURL)}
	default:
		return ChannelConfig{}
	}
}

func valuePtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// modelFromAPI maps an API channel to Terraform state. prior is the plan
// (create/update) or the previous state (read): when the API spells a value
// differently but it means the same thing (an email in another case, a URL
// with a normalized host or a trailing "/"), the user's spelling is kept so
// the server's normalization never shows up as a diff.
//
// Every config key the API returns is mapped, not only the one of the type:
// a stray key left by an older client then shows as drift and the next apply
// (which sends `config` wholesale) removes it.
func modelFromAPI(ch *Channel, prior channelModel) channelModel {
	return channelModel{
		ID:              types.StringValue(ch.ID),
		Name:            types.StringValue(ch.Name),
		Type:            types.StringValue(ch.Type),
		Enabled:         types.BoolValue(ch.Enabled),
		Email:           keepEmail(prior.Email, ch.Config.To),
		URL:             keepURL(prior.URL, ch.Config.URL),
		SlackWebhookURL: keepURL(prior.SlackWebhookURL, ch.Config.WebhookURL),
		CreatedAt:       types.StringValue(ch.CreatedAt),
	}
}

func keepEmail(prior types.String, api *string) types.String {
	if api == nil || *api == "" {
		return types.StringNull()
	}
	if known(prior) && strings.EqualFold(strings.TrimSpace(prior.ValueString()), *api) {
		return prior
	}
	return types.StringValue(*api)
}

func keepURL(prior types.String, api *string) types.String {
	if api == nil || *api == "" {
		return types.StringNull()
	}
	if known(prior) && sameURL(prior.ValueString(), *api) {
		return prior
	}
	return types.StringValue(*api)
}

func known(v types.String) bool { return !v.IsNull() && !v.IsUnknown() }

// sameURL reports whether a and b address the same endpoint once the
// normalizations a URL parser applies are ignored: scheme and host case, the
// default https port, and an empty path versus "/". Path, query and fragment
// are compared exactly (webhook tokens live there).
func sameURL(a, b string) bool {
	if a == b {
		return true
	}
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		ua.User.String() == ub.User.String() &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) &&
		effectivePort(ua) == effectivePort(ub) &&
		normalizedPath(ua) == normalizedPath(ub) &&
		ua.RawQuery == ub.RawQuery &&
		ua.Fragment == ub.Fragment
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

func normalizedPath(u *url.URL) string {
	if p := u.EscapedPath(); p != "" {
		return p
	}
	return "/"
}
