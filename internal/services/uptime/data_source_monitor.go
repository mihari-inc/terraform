package uptime

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ datasource.DataSourceWithConfigure        = (*monitorDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*monitorDataSource)(nil)
)

// mdSSLExpiryThreshold describes ssl_expiry_threshold_days: inside it the SSL
// probe reports the monitor degraded, which never pages.
const mdSSLExpiryThreshold = "Days before certificate expiry from which the monitor is `degraded` (null means " +
	"14): shown on status pages, but no incident is opened and nobody is paged. Only an expired or untrusted " +
	"certificate makes it `down`."

// NewMonitorDataSource returns the mihari_monitor data source.
func NewMonitorDataSource() datasource.DataSource { return &monitorDataSource{} }

type monitorDataSource struct{ client *client.Client }

type monitorDataSourceModel struct {
	monitorModel
	LastCheckedAt types.String `tfsdk:"last_checked_at"`
}

func (d *monitorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
}

func computedInt64(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, MarkdownDescription: desc}
}

func computedBool(desc string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, MarkdownDescription: desc}
}

func computedStringSet(desc string) schema.SetAttribute {
	return schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: desc}
}

func (d *monitorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one uptime monitor by `id` or by `name` (exactly one of them). Looking up by " +
			"name fails when no monitor or more than one monitor has that name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Monitor ID. Conflicts with `name`.",
				Validators:          []validator.String{uuidValidator()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exact monitor name. Conflicts with `id`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type":                 computedString("Check type: `http`, `tcp`, `ping`, `ssl`, `dns` or `browser`."),
			"target":               computedString("Checked URL, `host:port` or hostname."),
			"method":               computedString("HTTP method (null means `GET`)."),
			"expected_status_code": computedInt64("Expected HTTP status code (null means any 2xx)."),
			"keyword":              computedString("Text the response body must contain."),
			"request_body": schema.StringAttribute{
				Computed: true, Sensitive: true,
				MarkdownDescription: "HTTP request body.",
			},
			"request_headers": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "HTTP request headers, in the order they are sent.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": computedString("Header name."),
					"value": schema.StringAttribute{
						Computed: true, Sensitive: true,
						MarkdownDescription: "Header value.",
					},
				}},
			},
			"follow_redirects":          computedBool("Whether HTTP redirects are followed."),
			"dns_record_type":           computedString("DNS record type resolved (null means `A`)."),
			"dns_expected_value":        computedString("Value a resolved DNS record must contain."),
			"interval_seconds":          computedInt64("Seconds between checks."),
			"timeout_ms":                computedInt64("Check timeout in milliseconds."),
			"retries":                   computedInt64("Extra attempts within one check."),
			"degraded_threshold_ms":     computedInt64("Response time above which a successful check is degraded."),
			"verify_ssl":                computedBool("Whether an invalid certificate fails an `ssl` check."),
			"ssl_expiry_threshold_days": computedInt64(mdSSLExpiryThreshold),
			"regions":                   computedStringSet("Probe region codes."),
			"team":                      computedString("Owning team label."),
			"tags":                      computedStringSet("Tags."),
			"escalation_policy_id":      computedString("Escalation policy paged when the monitor goes down."),
			"github_repo":               computedString("GitHub repository (`owner/repo`) used by the AI SRE."),
			"data_source_ids":           computedStringSet("Telemetry sources and error applications correlated by the AI SRE."),
			"paused":                    computedBool("Whether checks are paused."),
			"status":                    computedString("Current status: `up`, `degraded`, `recovering`, `down`, `paused` or `maintenance`."),
			"last_checked_at":           computedString("Time of the last check (RFC 3339), null before the first one."),
			"created_at":                computedString("Creation timestamp (RFC 3339)."),
		},
	}
}

func (d *monitorDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *monitorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *monitorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg monitorDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := cfg.ID.ValueString()
	if cfg.ID.IsNull() {
		id = d.findMonitorID(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	m, err := GetMonitor(ctx, d.client, id)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Monitor not found", fmt.Sprintf("No monitor with ID %q exists in the organization.", id))
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read monitor", err)
		return
	}

	state := monitorDataSourceModel{
		// A data source always exposes a list (possibly empty), never null.
		monitorModel:  flattenMonitor(m, types.ListValueMust(headerObjectType, nil), &resp.Diagnostics),
		LastCheckedAt: framework.StringPtr(m.LastCheckedAt),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findMonitorID resolves an exact, unique monitor name.
func (d *monitorDataSource) findMonitorID(ctx context.Context, name string, diags *diag.Diagnostics) string {
	monitors, err := ListMonitors(ctx, d.client)
	if err != nil {
		framework.AddAPIError(diags, "list monitors", err)
		return ""
	}
	var ids []string
	for _, m := range monitors {
		if m.Name == name {
			ids = append(ids, m.ID)
		}
	}
	switch len(ids) {
	case 0:
		diags.AddError("Monitor not found", fmt.Sprintf("No monitor is named %q.", name))
	case 1:
		return ids[0]
	default:
		diags.AddError("Several monitors match",
			fmt.Sprintf("%d monitors are named %q (IDs: %s). Look the monitor up by id instead.",
				len(ids), name, strings.Join(ids, ", ")))
	}
	return ""
}
