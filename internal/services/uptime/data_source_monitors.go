package uptime

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var _ datasource.DataSourceWithConfigure = (*monitorsDataSource)(nil)

// NewMonitorsDataSource returns the mihari_monitors data source.
func NewMonitorsDataSource() datasource.DataSource { return &monitorsDataSource{} }

type monitorsDataSource struct{ client *client.Client }

type monitorsModel struct {
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Tag      types.String `tfsdk:"tag"`
	Paused   types.Bool   `tfsdk:"paused"`
	Monitors types.List   `tfsdk:"monitors"`
}

var monitorSummaryObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":                   types.StringType,
	"name":                 types.StringType,
	"type":                 types.StringType,
	"target":               types.StringType,
	"status":               types.StringType,
	"paused":               types.BoolType,
	"interval_seconds":     types.Int64Type,
	"regions":              types.SetType{ElemType: types.StringType},
	"tags":                 types.SetType{ElemType: types.StringType},
	"escalation_policy_id": types.StringType,
}}

func (d *monitorsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitors"
}

func (d *monitorsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the uptime monitors of the organization, optionally filtered. Filters combine " +
			"(a monitor must match all of them). Use the `mihari_monitor` data source for the full probe settings of one monitor.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only monitors whose name contains this text (case-insensitive).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only monitors of this type: `http`, `tcp`, `ping`, `ssl`, `dns` or `browser`.",
				Validators:          []validator.String{stringvalidator.OneOf(monitorTypes...)},
			},
			"tag": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only monitors carrying this tag (exact match).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"paused": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Only paused (`true`) or only active (`false`) monitors.",
			},
			"monitors": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Matching monitors, ordered by name then ID.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                   computedString("Monitor ID."),
					"name":                 computedString("Display name."),
					"type":                 computedString("Check type."),
					"target":               computedString("Checked URL, `host:port` or hostname."),
					"status":               computedString("Current status."),
					"paused":               computedBool("Whether checks are paused."),
					"interval_seconds":     computedInt64("Seconds between checks."),
					"regions":              computedStringSet("Probe region codes."),
					"tags":                 computedStringSet("Tags."),
					"escalation_policy_id": computedString("Escalation policy paged when the monitor goes down."),
				}},
			},
		},
	}
}

func (d *monitorsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *monitorsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg monitorsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	monitors, err := ListMonitors(ctx, d.client)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list monitors", err)
		return
	}
	matching := filterMonitors(monitors, cfg)
	sort.SliceStable(matching, func(i, j int) bool {
		if matching[i].Name != matching[j].Name {
			return matching[i].Name < matching[j].Name
		}
		return matching[i].ID < matching[j].ID
	})

	elems := make([]attr.Value, 0, len(matching))
	for _, m := range matching {
		obj, diags := types.ObjectValue(monitorSummaryObjectType.AttrTypes, map[string]attr.Value{
			"id":                   types.StringValue(m.ID),
			"name":                 types.StringValue(m.Name),
			"type":                 types.StringValue(m.Type),
			"target":               types.StringValue(m.Target),
			"status":               types.StringValue(m.Status),
			"paused":               types.BoolValue(m.IsPaused()),
			"interval_seconds":     types.Int64Value(m.IntervalSeconds),
			"regions":              stringSet(m.Regions),
			"tags":                 stringSet(m.Tags),
			"escalation_policy_id": framework.StringPtr(m.PolicyID()),
		})
		resp.Diagnostics.Append(diags...)
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(monitorSummaryObjectType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Monitors = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func filterMonitors(monitors []Monitor, cfg monitorsModel) []Monitor {
	name := strings.ToLower(cfg.Name.ValueString())
	out := make([]Monitor, 0, len(monitors))
	for _, m := range monitors {
		if !cfg.Name.IsNull() && !strings.Contains(strings.ToLower(m.Name), name) {
			continue
		}
		if !cfg.Type.IsNull() && m.Type != cfg.Type.ValueString() {
			continue
		}
		if !cfg.Tag.IsNull() && !slices.Contains(m.Tags, cfg.Tag.ValueString()) {
			continue
		}
		if !cfg.Paused.IsNull() && m.IsPaused() != cfg.Paused.ValueBool() {
			continue
		}
		out = append(out, m)
	}
	return out
}
