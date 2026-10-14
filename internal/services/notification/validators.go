package notification

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── attribute validators ───────────────────────────────────────────────────

// trimmedValidator rejects leading/trailing whitespace. The API trims names,
// so " ops " would be stored as "ops" and every apply would report an
// inconsistent result; failing at plan time is the actionable answer.
type trimmedValidator struct{}

var _ validator.String = trimmedValidator{}

func (trimmedValidator) Description(context.Context) string {
	return "must not start or end with whitespace"
}

func (v trimmedValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (trimmedValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	if s != strings.TrimSpace(s) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value",
			fmt.Sprintf("%s must not have leading or trailing whitespace (the API trims it), got %q.", req.Path, s))
	}
}

// emailPattern is a deliberately loose shape check (the API applies the
// strict one): something@domain.tld without whitespace.
var emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// emailValidator checks the shape of an email address.
type emailValidator struct{}

var _ validator.String = emailValidator{}

func (emailValidator) Description(context.Context) string { return "must be a valid email address" }

func (v emailValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (emailValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !emailPattern.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid email address",
			fmt.Sprintf("%s must be a valid email address, got %q.", req.Path, req.ConfigValue.ValueString()))
	}
}

// httpsURLValidator checks that a (sensitive) value is an absolute https://
// URL without embedded credentials. Its messages never echo the value: the
// URL is the credential of a webhook. Whether the host is PUBLIC can only be
// decided by the platform (it resolves the name), which answers 400.
type httpsURLValidator struct{}

var _ validator.String = httpsURLValidator{}

func (httpsURLValidator) Description(context.Context) string {
	return "must be an absolute https:// URL without embedded credentials"
}

func (v httpsURLValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (httpsURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if reason := httpsURLProblem(req.ConfigValue.ValueString()); reason != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid URL",
			fmt.Sprintf("%s must be an https:// URL: %s. (The value is sensitive and not shown.)", req.Path, reason))
	}
}

func httpsURLProblem(raw string) string {
	if raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, " \t\r\n") {
		return "it contains whitespace"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "it cannot be parsed"
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "the scheme is not https (plain http and other schemes are refused by the platform)"
	}
	if u.Hostname() == "" {
		return "it has no host"
	}
	if u.User != nil {
		return "it embeds credentials (user:password@), which the platform refuses"
	}
	return ""
}

// ── resource config validator ──────────────────────────────────────────────

// destinationValidator enforces "exactly the attribute matching type":
// email for type = "email", url for "webhook", slack_webhook_url for "slack",
// and none of the other two.
type destinationValidator struct{}

var _ resource.ConfigValidator = destinationValidator{}

func (destinationValidator) Description(context.Context) string {
	return "exactly the destination attribute matching type must be set: email (email), url (webhook) or " +
		"slack_webhook_url (slack)"
}

func (destinationValidator) MarkdownDescription(context.Context) string {
	return "exactly the destination attribute matching `type` must be set: `email` (`email`), `url` (`webhook`) " +
		"or `slack_webhook_url` (`slack`)"
}

func (destinationValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var channelType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &channelType)...)
	if resp.Diagnostics.HasError() || !known(channelType) {
		return
	}
	want, ok := destinationByType[channelType.ValueString()]
	if !ok {
		return // the OneOf validator on type reports it
	}

	for _, name := range destinationAttributes {
		var value types.String
		diags := req.Config.GetAttribute(ctx, path.Root(name), &value)
		resp.Diagnostics.Append(diags...)
		if diags.HasError() {
			return
		}
		switch {
		case name == want && value.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing channel destination",
				fmt.Sprintf("A notification channel with type = %q needs %s.", channelType.ValueString(), name))
		case name != want && known(value):
			resp.Diagnostics.AddAttributeError(path.Root(name), "Attribute not allowed for this channel type",
				fmt.Sprintf("%s can only be set when type = %q; a %q channel uses %s. Remove %s.",
					name, typeByDestination[name], channelType.ValueString(), want, name))
		}
	}
}
