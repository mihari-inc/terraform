package statuspage

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure        = (*statusPageResource)(nil)
	_ resource.ResourceWithImportState      = (*statusPageResource)(nil)
	_ resource.ResourceWithUpgradeState     = (*statusPageResource)(nil)
	_ resource.ResourceWithConfigValidators = (*statusPageResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*statusPageResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*statusPageResource)(nil)
)

// NewStatusPageResource returns the mihari_status_page resource.
func NewStatusPageResource() resource.Resource { return &statusPageResource{} }

type statusPageResource struct{ client *client.Client }

type statusPageModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Slug              types.String `tfsdk:"slug"`
	Subdomain         types.String `tfsdk:"subdomain"`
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
	HideWatermark     types.Bool   `tfsdk:"hide_watermark"`
	ShowOverallBanner types.Bool   `tfsdk:"show_overall_banner"`
	ShowUptimeHistory types.Bool   `tfsdk:"show_uptime_history"`
	ShowUptimePct     types.Bool   `tfsdk:"show_uptime_pct"`
	ShowResponseTimes types.Bool   `tfsdk:"show_response_times"`
	Noindex           types.Bool   `tfsdk:"noindex"`
	Theme             types.String `tfsdk:"theme"`
	HistoryWindow     types.Int64  `tfsdk:"history_window"`
	Announcement      types.Object `tfsdk:"announcement"`
	AllowedIPs        types.Set    `tfsdk:"allowed_ips"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	PasswordProtected types.Bool   `tfsdk:"password_protected"`
	CustomDomain      types.String `tfsdk:"custom_domain"`
	PublicURL         types.String `tfsdk:"public_url"`
	CreatedAt         types.String `tfsdk:"created_at"`
}

type announcementModel struct {
	Enabled types.Bool   `tfsdk:"enabled"`
	Text    types.String `tfsdk:"text"`
	Level   types.String `tfsdk:"level"`
}

var announcementAttrTypes = map[string]attr.Type{
	"enabled": types.BoolType,
	"text":    types.StringType,
	"level":   types.StringType,
}

func (r *statusPageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

func (r *statusPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *statusPageResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	return framework.V1StateUpgraders("mihari_status_page")
}

func (r *statusPageResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(path.MatchRoot("password_wo"), path.MatchRoot("password_wo_version")),
	}
}

func (r *statusPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg statusPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := r.request(ctx, plan, cfg, &resp.Diagnostics)
	body.Slug = client.Value(plan.Slug.ValueString())
	// The write-only password is only in the configuration. On create it is
	// sent whenever it is set (password_wo_version is then set too).
	if !cfg.PasswordWO.IsNull() && !cfg.PasswordWO.IsUnknown() {
		body.Password = client.Value(cfg.PasswordWO.ValueString())
	}
	if resp.Diagnostics.HasError() {
		return
	}

	page, err := CreateStatusPage(ctx, r.client, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create status page", err)
		return
	}
	resp.Diagnostics.Append(applyStatusPage(ctx, &plan, page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state statusPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	page, err := GetStatusPage(ctx, r.client, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read status page", err)
		return
	}
	resp.Diagnostics.Append(applyStatusPage(ctx, &state, page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *statusPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, prior statusPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := r.request(ctx, plan, cfg, &resp.Diagnostics)
	switch decidePassword(prior.PasswordWOVersion, plan.PasswordWOVersion, prior.PasswordProtected) {
	case passwordSet:
		if cfg.PasswordWO.IsNull() || cfg.PasswordWO.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("password_wo"), "Missing password",
				"password_wo must be set when password_wo_version is set.")
			return
		}
		body.Password = client.Value(cfg.PasswordWO.ValueString())
	case passwordClear:
		body.Password = client.Value("")
	case passwordKeep:
	}
	if resp.Diagnostics.HasError() {
		return
	}

	page, err := UpdateStatusPage(ctx, r.client, prior.ID.ValueString(), body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update status page", err)
		return
	}
	resp.Diagnostics.Append(applyStatusPage(ctx, &plan, page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state statusPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteStatusPage(ctx, r.client, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete status page", err)
	}
}

func (r *statusPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !uuidRE.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the ID (a UUID) of a status page, got %q.", req.ID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// request builds the body shared by create and update: the full desired
// state, with null for cleared nullable fields and without the
// Optional+Computed fields the configuration does not set.
func (r *statusPageResource) request(ctx context.Context, plan, cfg statusPageModel, diags *diag.Diagnostics) StatusPageRequest {
	body := StatusPageRequest{
		Name:              client.Value(plan.Name.ValueString()),
		Subdomain:         framework.NullableString(plan.Subdomain),
		Headline:          framework.NullableString(plan.Headline),
		WebsiteURL:        framework.NullableString(plan.WebsiteURL),
		BrandColor:        framework.NullableString(plan.BrandColor),
		BrandColorTo:      framework.NullableString(plan.BrandColorTo),
		CustomCSS:         framework.NullableString(plan.CustomCSS),
		MetaTitle:         framework.NullableString(plan.MetaTitle),
		MetaDescription:   framework.NullableString(plan.MetaDescription),
		IsPublic:          framework.OptBool(plan.IsPublic),
		HideWatermark:     framework.OptBool(plan.HideWatermark),
		ShowOverallBanner: framework.OptBool(plan.ShowOverallBanner),
		ShowUptimeHistory: framework.OptBool(plan.ShowUptimeHistory),
		ShowUptimePct:     framework.OptBool(plan.ShowUptimePct),
		ShowResponseTimes: framework.OptBool(plan.ShowResponseTimes),
		Noindex:           framework.OptBool(plan.Noindex),
		Theme:             framework.OptString(plan.Theme),
		HistoryWindow:     framework.OptInt64(plan.HistoryWindow),
		AllowedIPs:        framework.OptStringSet(ctx, plan.AllowedIPs, true, diags),
	}
	// Only managed when configured (the Translations UI edits them too).
	if !cfg.DefaultLocale.IsNull() {
		body.DefaultLocale = framework.OptString(plan.DefaultLocale)
	}
	if !cfg.Locales.IsNull() {
		body.Locales = framework.OptStringList(ctx, plan.Locales, false, diags)
	}
	body.Announcement = announcementRequest(ctx, plan.Announcement, diags)
	return body
}

func announcementRequest(ctx context.Context, v types.Object, diags *diag.Diagnostics) client.Opt[Announcement] {
	if v.IsUnknown() {
		return client.Opt[Announcement]{}
	}
	if v.IsNull() {
		return client.Null[Announcement]()
	}
	var m announcementModel
	diags.Append(v.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	return client.Value(Announcement{
		Enabled: m.Enabled.ValueBool(),
		Text:    m.Text.ValueString(),
		Level:   m.Level.ValueString(),
	})
}

// applyStatusPage copies the API answer into m. The write-only password and
// its version are inputs only and are left as they are.
func applyStatusPage(ctx context.Context, m *statusPageModel, p *StatusPage) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(p.ID)
	m.Name = types.StringValue(p.Name)
	m.Slug = types.StringValue(p.Slug)
	m.Subdomain = framework.StringPtr(p.Subdomain)
	m.Headline = framework.StringPtr(p.Headline)
	m.WebsiteURL = framework.StringPtr(p.WebsiteURL)
	m.BrandColor = framework.StringPtr(p.BrandColor)
	m.BrandColorTo = framework.StringPtr(p.BrandColorTo)
	m.CustomCSS = framework.StringPtr(p.CustomCSS)
	m.MetaTitle = framework.StringPtr(p.MetaTitle)
	m.MetaDescription = framework.StringPtr(p.MetaDescription)
	m.DefaultLocale = types.StringValue(p.DefaultLocale)
	m.Locales = framework.StringList(p.Locales)
	m.IsPublic = types.BoolValue(p.IsPublic)
	m.HideWatermark = types.BoolValue(p.HideWatermark)
	m.ShowOverallBanner = types.BoolValue(p.ShowOverallBanner)
	m.ShowUptimeHistory = types.BoolValue(p.ShowUptimeHistory)
	m.ShowUptimePct = types.BoolValue(p.ShowUptimePct)
	m.ShowResponseTimes = types.BoolValue(p.ShowResponseTimes)
	m.Noindex = types.BoolValue(p.Noindex)
	m.Theme = types.StringValue(p.Theme)
	m.HistoryWindow = types.Int64Value(p.HistoryWindow)
	m.PasswordProtected = types.BoolValue(p.PasswordProtected)
	m.CustomDomain = framework.StringPtr(p.CustomDomain)
	m.PublicURL = framework.StringPtr(p.PublicURL)
	m.CreatedAt = types.StringValue(p.CreatedAt)

	announcement, d := announcementValue(p.Announcement)
	diags.Append(d...)
	m.Announcement = announcement

	m.AllowedIPs = allowedIPsValue(ctx, m.AllowedIPs, p.AllowedIPs, &diags)
	return diags
}

// announcementValue maps the API banner. A disabled banner without text
// displays nothing and is what the web editor saves when the announcement
// form is left empty: it is reported as null (a configuration cannot express
// it, `text` must be non-empty), so saving the settings in the UI does not
// show up as drift.
func announcementValue(a *Announcement) (types.Object, diag.Diagnostics) {
	if a == nil || (!a.Enabled && a.Text == "") {
		return types.ObjectNull(announcementAttrTypes), nil
	}
	return types.ObjectValue(announcementAttrTypes, map[string]attr.Value{
		"enabled": types.BoolValue(a.Enabled),
		"text":    types.StringValue(a.Text),
		"level":   types.StringValue(a.Level),
	})
}

// allowedIPsValue keeps an unset allow-list null (the API always answers an
// array) and keeps the configured spelling of semantically equal entries.
func allowedIPsValue(ctx context.Context, known types.Set, api []string, diags *diag.Diagnostics) types.Set {
	var spelled []string
	if !known.IsNull() && !known.IsUnknown() {
		diags.Append(known.ElementsAs(ctx, &spelled, false)...)
	}
	return framework.SetOrNull(known, preferSpelling(spelled, api))
}
