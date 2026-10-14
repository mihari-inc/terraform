package organization

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var _ datasource.DataSourceWithConfigure = (*regionsDataSource)(nil)

// NewRegionsDataSource returns the mihari_regions data source.
func NewRegionsDataSource() datasource.DataSource { return &regionsDataSource{} }

type regionsDataSource struct{ client *client.Client }

type regionsModel struct {
	EnabledOnly types.Bool `tfsdk:"enabled_only"`
	Codes       types.List `tfsdk:"codes"`
	Regions     types.List `tfsdk:"regions"`
}

var regionObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"code":     types.StringType,
	"label":    types.StringType,
	"city":     types.StringType,
	"provider": types.StringType,
	"enabled":  types.BoolType,
	"status":   types.StringType,
}}

func (d *regionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_regions"
}

func (d *regionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the probe regions a monitor can run from. A monitor's `regions` must only " +
			"contain codes of enabled regions.",
		Attributes: map[string]schema.Attribute{
			"enabled_only": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Only return regions monitors can select. Defaults to `true`.",
			},
			"codes": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Codes of the returned regions, in display order — handy for `regions = data.mihari_regions.all.codes`.",
			},
			"regions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Returned regions, in display order.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"code":     schema.StringAttribute{Computed: true, MarkdownDescription: "Region code, e.g. `EU-WEST-1`."},
					"label":    schema.StringAttribute{Computed: true, MarkdownDescription: "Display label."},
					"city":     schema.StringAttribute{Computed: true, MarkdownDescription: "City of the probes."},
					"provider": schema.StringAttribute{Computed: true, MarkdownDescription: "Cloud provider hosting the probes."},
					"enabled":  schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether monitors can select it."},
					"status":   schema.StringAttribute{Computed: true, MarkdownDescription: "`online`, `degraded`, `offline` or `disabled`."},
				}},
			},
		},
	}
}

func (d *regionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *regionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg regionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	enabledOnly := cfg.EnabledOnly.IsNull() || cfg.EnabledOnly.ValueBool()

	regions, err := ListRegions(ctx, d.client)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list regions", err)
		return
	}

	codes := make([]string, 0, len(regions))
	elems := make([]attr.Value, 0, len(regions))
	for _, r := range regions {
		if enabledOnly && !r.Enabled {
			continue
		}
		codes = append(codes, r.Code)
		obj, diags := types.ObjectValue(regionObjectType.AttrTypes, map[string]attr.Value{
			"code":     types.StringValue(r.Code),
			"label":    types.StringValue(r.Label),
			"city":     framework.StringPtr(r.City),
			"provider": framework.StringPtr(r.Provider),
			"enabled":  types.BoolValue(r.Enabled),
			"status":   types.StringValue(r.Status),
		})
		resp.Diagnostics.Append(diags...)
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(regionObjectType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Codes = framework.StringList(codes)
	cfg.Regions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
