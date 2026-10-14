package statuspage

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

const statusPageSchemaVersion = 1

func (r *statusPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: statusPageSchemaVersion,
		MarkdownDescription: "Manages a public status page. Sections and components are managed with " +
			"`mihari_status_page_section` and `mihari_status_page_component`.\n\n" +
			"**Billing:** every status page counts against the `status pages` quota (Free: 1 page, hard cap; " +
			"Platform: 1 included, then billed per page per month). Password protection and the IP allow-list are " +
			"Platform add-ons billed per page per month; enabling them on the Free plan fails with HTTP 403.\n\n" +
			"**Settings ownership:** the display settings that have a documented default (`is_public`, `theme`, " +
			"`history_window`, the `show_*` toggles, …) are authoritative — a change made in the web UI is reverted " +
			"on the next apply. `default_locale` and `locales` are only managed when set (the Translations tab of the " +
			"web UI also edits them).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Status page ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the page (1 to 255 characters, no surrounding whitespace), shown as its title.",
				Validators:          nameValidators(),
			},
			"slug": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Routing key of the page: `https://<slug>.status.mihari.io` and `/status/<slug>`. " +
					"A DNS label (lowercase letters, digits and dashes, 1 to 63 characters, no leading or trailing " +
					"dash), unique across **all** Mihari organizations. The slug is immutable: changing it **destroys " +
					"and recreates** the page, which deletes its subscribers, maintenance windows, translations and " +
					"custom domain and unpublishes its incidents. Consider `lifecycle { prevent_destroy = true }`.",
				Validators:    []validator.String{dnsLabelValidator("slug")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"subdomain": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Vanity label serving the page at `https://<subdomain>.status.mihari.io` instead " +
					"of the slug. Same format as `slug`; must not be another page's slug or subdomain (HTTP 409). " +
					"Unset: the slug is used.",
				Validators: []validator.String{dnsLabelValidator("subdomain")},
			},
			"headline": nullableText("Headline shown under the page title (translatable in the web UI)."),
			"website_url": nullableText("Link to your website, opened by the logo of the page header (e.g. " +
				"`https://example.com`). Stored as written: the API does not validate it."),
			"brand_color": nullableText("Brand color, as a CSS color (e.g. `#4f46e5`). Stored as written: the API " +
				"does not validate it."),
			"brand_color_to": nullableText("Second stop of the brand color gradient, as a CSS color. Unset: a plain " +
				"`brand_color` is used."),
			"custom_css": nullableText("CSS injected into the public page in a `<style>` tag. (Custom `<head>` " +
				"HTML cannot be set through the API: it would run scripts on the platform origin.)"),
			"meta_title":       nullableText("`<title>` of the public page (defaults to the page name)."),
			"meta_description": nullableText("`<meta name=\"description\">` of the public page."),
			"default_locale": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Default language of the page. The server default is `en`. Must be one of " +
					"`locales`. Only managed when set: removing it from the configuration keeps the current value." +
					framework.UIOwnedNote,
				Validators: []validator.String{localeValidator()},
			},
			"locales": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Languages the page is available in, in the order of the public language " +
					"switcher. Must contain `default_locale`. The server default is `[\"en\"]`. Only managed when set: " +
					"adding a translation in the web UI appends to this list, so leave it unset if translations are " +
					"managed in the UI. Removing a locale here leaves its translated texts orphaned on the server." +
					framework.UIOwnedNote,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(localeValidator()),
				},
			},
			"is_public":           defaultBool(true, "Whether the page is published. When `false` the public URL answers 404 and the custom domain stops serving it."),
			"hide_watermark":      defaultBool(false, "Hide the \"Powered by Mihari\" footer."),
			"show_overall_banner": defaultBool(true, "Show the overall status banner at the top of the page."),
			"show_uptime_history": defaultBool(true, "Show the daily uptime bars of each component."),
			"show_uptime_pct":     defaultBool(true, "Show the uptime percentage of each component."),
			"show_response_times": defaultBool(false, "Show response time charts for monitor-backed components."),
			"noindex":             defaultBool(false, "Ask search engines not to index the page (`<meta name=\"robots\" content=\"noindex\">`)."),
			"theme": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultTheme),
				MarkdownDescription: "Color theme: `light`, `dark` or `system` (follows the visitor's preference). Defaults to `system`.",
				Validators:          []validator.String{stringvalidator.OneOf(themes...)},
			},
			"history_window": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultHistoryWindow),
				MarkdownDescription: "Number of days of uptime history shown: `7`, `30` or `90`. Defaults to `90`.",
				Validators:          []validator.Int64{int64validator.OneOf(historyWindows...)},
			},
			"announcement": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Banner shown at the top of the page. Removing the block removes the " +
					"announcement.",
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(false),
						MarkdownDescription: "Whether the banner is displayed. Defaults to `false` (kept as a draft).",
					},
					"text": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Text of the banner.",
						Validators:          []validator.String{nonEmpty()},
					},
					"level": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(defaultAnnounceLevel),
						MarkdownDescription: "Severity, which sets the banner color: `info`, `warning` or `critical`. Defaults to `info`.",
						Validators:          []validator.String{stringvalidator.OneOf(announcementLvls...)},
					},
				},
			},
			"allowed_ips": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "IP allow-list: only visitors from these IPv4/IPv6 addresses or CIDR blocks can " +
					"see the page. Unset or empty: no restriction (removing the attribute removes the restriction). " +
					"**Platform add-on, billed per page per month** " +
					"(HTTP 403 on the Free plan). Note that the public page matches IPv6 visitors by exact address only.",
				Validators: []validator.Set{setvalidator.ValueStringsAre(ipOrCIDRValidator{})},
			},
			"password_wo": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				MarkdownDescription: "Password visitors must enter to see the page. **Write-only** (Terraform ≥ 1.11): " +
					"it is never stored in the state. It is sent when the page is created and whenever " +
					"`password_wo_version` changes — changing only the password does nothing. Requires " +
					"`password_wo_version`. Remove both attributes to remove the password protection. Every send " +
					"re-hashes the password, which signs current visitors out. Can be fed from an ephemeral value " +
					"(ephemeral variable or resource). **Platform add-on, billed per page per month** (HTTP 403 on " +
					"the Free plan).",
				Validators: []validator.String{nonEmpty()},
			},
			"password_wo_version": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "Version of `password_wo`. Change it (e.g. increment it) to send a new password. " +
					"Required with `password_wo`. If the password is removed outside Terraform while this is set, the " +
					"next apply sends the configured password again.",
			},
			"password_protected": schema.BoolAttribute{
				Computed: true,
				MarkdownDescription: "Whether visitors need a password. When the password is not managed by " +
					"Terraform (no `password_wo_version`), a password set in the web UI is left untouched.",
				PlanModifiers: []planmodifier.Bool{passwordProtectedModifier{}},
			},
			"custom_domain": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Active custom domain serving the page, if any. Custom domains are claimed and " +
					"verified in the web UI; this is null while the domain is pending or the page is not public.",
			},
			"public_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Public URL of the page (custom domain, subdomain or slug URL, in that order).",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// nullableText is a plain Optional string backed by a nullable column:
// unset clears it server-side.
func nullableText(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: description + " Unset clears it.",
		Validators:          []validator.String{nonEmpty()},
	}
}

// defaultBool is an authoritative toggle with a fixed, documented default.
func defaultBool(def bool, description string) schema.BoolAttribute {
	word := "false"
	if def {
		word = "true"
	}
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(def),
		MarkdownDescription: description + " Defaults to `" + word + "`.",
	}
}
