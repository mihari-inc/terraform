package telemetry

import (
	"context"
	"fmt"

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
	_ datasource.DataSourceWithConfigure        = (*telemetrySourceDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*telemetrySourceDataSource)(nil)
)

// NewTelemetrySourceDataSource returns the mihari_telemetry_source data source.
func NewTelemetrySourceDataSource() datasource.DataSource { return &telemetrySourceDataSource{} }

type telemetrySourceDataSource struct{ client *client.Client }

type telemetrySourceDataModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Slug        types.String `tfsdk:"slug"`
	Description types.String `tfsdk:"description"`
	Environment types.String `tfsdk:"environment"`
	Signals     types.Set    `tfsdk:"signals"`
	Protocols   types.Set    `tfsdk:"protocols"`
	Paused      types.Bool   `tfsdk:"paused"`
	TokenPrefix types.String `tfsdk:"token_prefix"`
	PublicKey   types.String `tfsdk:"public_key"`
	LastEventAt types.String `tfsdk:"last_event_at"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (d *telemetrySourceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_telemetry_source"
}

func (d *telemetrySourceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a telemetry source by `id` or by exact `name` (exactly one of them). Error " +
			"applications are not telemetry sources and are never matched. The ingest token is not exposed: the API " +
			"only returns it when the source is created or its token rotated (see the `mihari_telemetry_source` resource).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "ID (a UUID) of the telemetry source. Conflicts with `name`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidPattern, "must be the ID (a UUID) of a telemetry source"),
				},
			},
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Exact (case-sensitive) name of the telemetry source. Names are not unique: " +
					"the lookup fails when several sources share it — use `id` then. Conflicts with `id`.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"slug":        schema.StringAttribute{Computed: true, MarkdownDescription: mdSlug},
			"description": schema.StringAttribute{Computed: true, MarkdownDescription: "Free-text description (null when unset)."},
			"environment": schema.StringAttribute{Computed: true, MarkdownDescription: "Environment label."},
			"signals": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Signals the source receives (`logs`, `metrics`, `traces`).",
			},
			"protocols": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Ingest protocols enabled by the signals (`otlp`, `vector`, `prometheus`).",
			},
			"paused":       schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether ingestion is paused."},
			"token_prefix": schema.StringAttribute{Computed: true, MarkdownDescription: mdTokenPrefix},
			"public_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: mdPublicKey,
			},
			"last_event_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Time of the last ingested event (RFC 3339), null when nothing was ingested yet.",
			},
			"created_at": schema.StringAttribute{Computed: true, MarkdownDescription: mdCreatedAt},
		},
	}
}

func (d *telemetrySourceDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *telemetrySourceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *telemetrySourceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg telemetrySourceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var src *Source
	if !cfg.ID.IsNull() {
		src = d.byID(ctx, cfg.ID.ValueString(), &resp.Diagnostics)
	} else {
		src = d.byName(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
	}
	if src == nil || resp.Diagnostics.HasError() {
		return
	}

	state := telemetrySourceDataModel{
		ID:          types.StringValue(src.ID),
		Name:        types.StringValue(src.Name),
		Slug:        types.StringValue(src.Slug),
		Description: framework.StringPtr(src.Description),
		Environment: types.StringValue(src.Environment),
		Signals:     framework.StringSet(src.Signals),
		Protocols:   framework.StringSet(src.Protocols),
		Paused:      types.BoolValue(src.Paused),
		TokenPrefix: types.StringValue(src.TokenPrefix),
		PublicKey:   types.StringValue(src.PublicKey),
		LastEventAt: framework.StringPtr(src.LastEventAt),
		CreatedAt:   types.StringValue(src.CreatedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (d *telemetrySourceDataSource) byID(ctx context.Context, id string, diags *diag.Diagnostics) *Source {
	src, err := GetSource(ctx, d.client, KindTelemetry, id)
	if err != nil {
		if client.IsNotFound(err) {
			diags.AddError("Telemetry source not found",
				fmt.Sprintf("No telemetry source has the ID %q in this organization (error applications are not "+
					"telemetry sources).", id))
			return nil
		}
		framework.AddAPIError(diags, "read telemetry source", err)
		return nil
	}
	return src
}

func (d *telemetrySourceDataSource) byName(ctx context.Context, name string, diags *diag.Diagnostics) *Source {
	sources, err := ListSources(ctx, d.client, KindTelemetry, name)
	if err != nil {
		framework.AddAPIError(diags, "list telemetry sources", err)
		return nil
	}
	matches := matchName(sources, name)
	switch len(matches) {
	case 0:
		diags.AddError("Telemetry source not found",
			fmt.Sprintf("No telemetry source of the organization is named %q.", name))
		return nil
	case 1:
		return &matches[0]
	default:
		diags.AddError("Several telemetry sources match",
			fmt.Sprintf("%d telemetry sources are named %q; look the source up by id instead.", len(matches), name))
		return nil
	}
}

// matchName keeps the exact (case-sensitive) name matches, whatever the
// server-side filter does (exact or substring).
func matchName(sources []Source, name string) []Source {
	var out []Source
	for _, s := range sources {
		if s.Name == name {
			out = append(out, s)
		}
	}
	return out
}
