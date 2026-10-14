package statuspage

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var _ datasource.DataSourceWithConfigure = (*statusPageDataSource)(nil)

// NewStatusPageDataSource returns the mihari_status_page data source.
func NewStatusPageDataSource() datasource.DataSource { return &statusPageDataSource{} }

type statusPageDataSource struct{ client *client.Client }

type statusPageDataModel struct {
	ID                types.String `tfsdk:"id"`
	Slug              types.String `tfsdk:"slug"`
	Name              types.String `tfsdk:"name"`
	Subdomain         types.String `tfsdk:"subdomain"`
	CustomDomain      types.String `tfsdk:"custom_domain"`
	PublicURL         types.String `tfsdk:"public_url"`
	Headline          types.String `tfsdk:"headline"`
	WebsiteURL        types.String `tfsdk:"website_url"`
	BrandColor        types.String `tfsdk:"brand_color"`
	BrandColorTo      types.String `tfsdk:"brand_color_to"`
	CustomCSS         types.String `tfsdk:"custom_css"`
	MetaTitle         types.String `tfsdk:"meta_title"`
	MetaDescription   types.String `tfsdk:"meta_description"`
	DefaultLocale     types.String `tfsdk:"default_locale"`
	Locales           types.List   `tfsdk:"locales"`
	IsPublic          types.Bool   `tfsdk:"is_public"`
	PasswordProtected types.Bool   `tfsdk:"password_protected"`
	AllowedIPs        types.Set    `tfsdk:"allowed_ips"`
	HideWatermark     types.Bool   `tfsdk:"hide_watermark"`
	ShowOverallBanner types.Bool   `tfsdk:"show_overall_banner"`
	ShowUptimeHistory types.Bool   `tfsdk:"show_uptime_history"`
	ShowUptimePct     types.Bool   `tfsdk:"show_uptime_pct"`
	ShowResponseTimes types.Bool   `tfsdk:"show_response_times"`
	Noindex           types.Bool   `tfsdk:"noindex"`
	Theme             types.String `tfsdk:"theme"`
	HistoryWindow     types.Int64  `tfsdk:"history_window"`
	Announcement      types.Object `tfsdk:"announcement"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
}

func (d *statusPageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

func (d *statusPageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: description}
	}
	boolean := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a status page of the organization by `id` or `slug` (exactly one). The " +
			"password is never readable; `password_protected` tells whether one is set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "ID of the page. Exactly one of `id` and `slug` must be set.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("slug")),
					uuidValidator(),
				},
			},
			"slug": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Slug of the page (exact match). Exactly one of `id` and `slug` must be set.",
				Validators:          []validator.String{dnsLabelValidator("slug")},
			},
			"name":                str("Name of the page."),
			"subdomain":           str("Vanity label (`<subdomain>.status.mihari.io`), null when the slug is used."),
			"custom_domain":       str("Active custom domain, if any."),
			"public_url":          str("Public URL of the page."),
			"headline":            str("Headline shown under the title."),
			"website_url":         str("Link to the organization's website."),
			"brand_color":         str("Brand color."),
			"brand_color_to":      str("Second stop of the brand color gradient."),
			"custom_css":          str("Custom CSS of the page."),
			"meta_title":          str("`<title>` of the public page."),
			"meta_description":    str("`<meta name=\"description\">` of the public page."),
			"default_locale":      str("Default language."),
			"is_public":           boolean("Whether the page is published."),
			"password_protected":  boolean("Whether visitors need a password."),
			"hide_watermark":      boolean("Whether the \"Powered by Mihari\" footer is hidden."),
			"show_overall_banner": boolean("Whether the overall status banner is shown."),
			"show_uptime_history": boolean("Whether daily uptime bars are shown."),
			"show_uptime_pct":     boolean("Whether uptime percentages are shown."),
			"show_response_times": boolean("Whether response time charts are shown."),
			"noindex":             boolean("Whether search engines are asked not to index the page."),
			"theme":               str("`light`, `dark` or `system`."),
			"created_at":          str("Creation timestamp (RFC 3339)."),
			"updated_at":          str("Last update timestamp (RFC 3339)."),
			"locales": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Languages of the page, in language switcher order.",
			},
			"allowed_ips": schema.SetAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "IP allow-list (empty: no restriction).",
			},
			"history_window": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Days of uptime history shown (`7`, `30` or `90`).",
			},
			"announcement": schema.SingleNestedAttribute{
				Computed: true,
				MarkdownDescription: "Banner shown at the top of the page, null when none (a disabled banner " +
					"without text is reported as null).",
				Attributes: map[string]schema.Attribute{
					"enabled": boolean("Whether the banner is displayed."),
					"text":    str("Text of the banner."),
					"level":   str("`info`, `warning` or `critical`."),
				},
			},
		},
	}
}

func (d *statusPageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *statusPageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg statusPageDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	page, ok := d.find(ctx, cfg, resp)
	if !ok {
		return
	}

	announcement, diags := announcementValue(page.Announcement)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := statusPageDataModel{
		// UUIDs are case-insensitive: keep the configured spelling of id.
		ID:                idValue(cfg.ID, page.ID),
		Slug:              types.StringValue(page.Slug),
		Name:              types.StringValue(page.Name),
		Subdomain:         framework.StringPtr(page.Subdomain),
		CustomDomain:      framework.StringPtr(page.CustomDomain),
		PublicURL:         framework.StringPtr(page.PublicURL),
		Headline:          framework.StringPtr(page.Headline),
		WebsiteURL:        framework.StringPtr(page.WebsiteURL),
		BrandColor:        framework.StringPtr(page.BrandColor),
		BrandColorTo:      framework.StringPtr(page.BrandColorTo),
		CustomCSS:         framework.StringPtr(page.CustomCSS),
		MetaTitle:         framework.StringPtr(page.MetaTitle),
		MetaDescription:   framework.StringPtr(page.MetaDescription),
		DefaultLocale:     types.StringValue(page.DefaultLocale),
		Locales:           framework.StringList(page.Locales),
		IsPublic:          types.BoolValue(page.IsPublic),
		PasswordProtected: types.BoolValue(page.PasswordProtected),
		AllowedIPs:        framework.StringSet(page.AllowedIPs),
		HideWatermark:     types.BoolValue(page.HideWatermark),
		ShowOverallBanner: types.BoolValue(page.ShowOverallBanner),
		ShowUptimeHistory: types.BoolValue(page.ShowUptimeHistory),
		ShowUptimePct:     types.BoolValue(page.ShowUptimePct),
		ShowResponseTimes: types.BoolValue(page.ShowResponseTimes),
		Noindex:           types.BoolValue(page.Noindex),
		Theme:             types.StringValue(page.Theme),
		HistoryWindow:     types.Int64Value(page.HistoryWindow),
		Announcement:      announcement,
		CreatedAt:         types.StringValue(page.CreatedAt),
		UpdatedAt:         types.StringValue(page.UpdatedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// find resolves the page by id, or by slug (exact match, at most one page:
// slugs are globally unique).
func (d *statusPageDataSource) find(ctx context.Context, cfg statusPageDataModel, resp *datasource.ReadResponse) (*StatusPage, bool) {
	if !cfg.ID.IsNull() {
		page, err := GetStatusPage(ctx, d.client, cfg.ID.ValueString())
		if client.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Status page not found",
				fmt.Sprintf("No status page of the organization has the ID %q.", cfg.ID.ValueString()))
			return nil, false
		}
		if err != nil {
			framework.AddAPIError(&resp.Diagnostics, "read status page", err)
			return nil, false
		}
		return page, true
	}

	slug := cfg.Slug.ValueString()
	pages, err := ListStatusPages(ctx, d.client, slug)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list status pages", err)
		return nil, false
	}
	var matches []StatusPage
	for _, p := range pages {
		if p.Slug == slug {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		resp.Diagnostics.AddAttributeError(path.Root("slug"), "Status page not found",
			fmt.Sprintf("No status page of the organization has the slug %q.", slug))
		return nil, false
	case 1:
		return &matches[0], true
	default:
		resp.Diagnostics.AddAttributeError(path.Root("slug"), "Several status pages match",
			fmt.Sprintf("%d status pages have the slug %q; look the page up by id instead.", len(matches), slug))
		return nil, false
	}
}
