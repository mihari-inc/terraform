// Package framework holds the provider implementation shared by the real
// provider (internal/provider) and the test harness (internal/acctest):
// configuration, the client handed to resources, and schema/state helpers.
//
// It deliberately knows nothing about individual resources: the resource and
// data source lists are injected, so each service package can be tested with
// a provider that contains only what it needs.
package framework

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

const (
	// EnvAPIURL and EnvAPIToken are the environment fallbacks of the provider block.
	EnvAPIURL   = "MIHARI_API_URL"
	EnvAPIToken = "MIHARI_API_TOKEN"
	// EnvOrganizationID is the v1 variable, accepted and ignored.
	EnvOrganizationID = "MIHARI_ORGANIZATION_ID"
)

// Options configures a Provider instance.
type Options struct {
	Version     string
	Commit      string
	Resources   []func() resource.Resource
	DataSources []func() datasource.DataSource
	// DefaultAPIURL / DefaultAPIToken override the built-in defaults and the
	// environment. Used by the test harness to point at an in-process fake.
	DefaultAPIURL   string
	DefaultAPIToken string
}

// Provider is the Mihari provider.
type Provider struct {
	opts Options
}

var _ provider.Provider = (*Provider)(nil)

// New returns a provider factory.
func New(opts Options) func() provider.Provider {
	return func() provider.Provider { return &Provider{opts: opts} }
}

type providerModel struct {
	APIURL         types.String `tfsdk:"api_url"`
	APIToken       types.String `tfsdk:"api_token"`
	OrganizationID types.String `tfsdk:"organization_id"`
}

// Metadata implements provider.Provider.
func (p *Provider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "mihari"
	resp.Version = p.opts.Version
}

// Schema implements provider.Provider.
func (p *Provider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [Mihari](https://mihari.io) uptime monitoring, on-call, alerting, status pages " +
			"and telemetry configuration as code, through the Mihari `/v1` API.",
		Attributes: map[string]schema.Attribute{
			"api_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the Mihari platform. Defaults to `" + client.DefaultBaseURL +
					"`. Can also be set with the `" + EnvAPIURL + "` environment variable.",
			},
			"api_token": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Organization API token (`mih_live_…`), created under **Settings → Organization → " +
					"API tokens**. The token determines the organization every resource belongs to. Can also be set " +
					"with the `" + EnvAPIToken + "` environment variable.",
			},
			"organization_id": schema.StringAttribute{
				Optional: true,
				DeprecationMessage: "organization_id is ignored since v2.0.0: the API token determines the organization. " +
					"Remove it from the provider block.",
				MarkdownDescription: "**Deprecated, ignored.** Kept so v1 configurations still parse: the API token " +
					"determines the organization.",
			},
		},
	}
}

// Configure implements provider.Provider.
func (p *Provider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.APIURL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_url"), "Unknown Mihari API URL",
			"The provider cannot be configured with a value only known after apply. Use a static value or the "+EnvAPIURL+" environment variable.")
	}
	if cfg.APIToken.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_token"), "Unknown Mihari API token",
			"The provider cannot be configured with a value only known after apply. Use a static value or the "+EnvAPIToken+" environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiURL := firstNonEmpty(cfg.APIURL.ValueString(), p.opts.DefaultAPIURL, os.Getenv(EnvAPIURL), client.DefaultBaseURL)
	token := firstNonEmpty(cfg.APIToken.ValueString(), p.opts.DefaultAPIToken, os.Getenv(EnvAPIToken))
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_token"), "Missing Mihari API token",
			"Set api_token in the provider block or the "+EnvAPIToken+" environment variable. "+
				"Create a token under Settings → Organization → API tokens.")
		return
	}

	c, err := client.New(client.Config{
		BaseURL:   apiURL,
		Token:     token,
		UserAgent: p.userAgent(req.TerraformVersion),
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid Mihari provider configuration", err.Error())
		return
	}

	data := &ProviderData{Client: c}
	resp.ResourceData = data
	resp.DataSourceData = data
}

// Resources implements provider.Provider.
func (p *Provider) Resources(_ context.Context) []func() resource.Resource {
	return p.opts.Resources
}

// DataSources implements provider.Provider.
func (p *Provider) DataSources(_ context.Context) []func() datasource.DataSource {
	return p.opts.DataSources
}

func (p *Provider) userAgent(terraformVersion string) string {
	version := p.opts.Version
	if version == "" {
		version = "dev"
	}
	ua := fmt.Sprintf("terraform-provider-mihari/%s (+https://registry.terraform.io/providers/mihari-inc/mihari)", version)
	if terraformVersion != "" {
		ua += " Terraform/" + terraformVersion
	}
	return ua
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
