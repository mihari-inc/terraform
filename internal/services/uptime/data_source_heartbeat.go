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
	_ datasource.DataSourceWithConfigure        = (*heartbeatDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*heartbeatDataSource)(nil)
)

// NewHeartbeatDataSource returns the mihari_heartbeat data source.
func NewHeartbeatDataSource() datasource.DataSource { return &heartbeatDataSource{} }

type heartbeatDataSource struct{ client *client.Client }

type heartbeatDataSourceModel struct {
	heartbeatModel
	Status         types.String `tfsdk:"status"`
	LastPingAt     types.String `tfsdk:"last_ping_at"`
	NextExpectedAt types.String `tfsdk:"next_expected_at"`
}

func (d *heartbeatDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_heartbeat"
}

func (d *heartbeatDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one heartbeat by `id` or by `name` (exactly one of them) — for example to hand " +
			"its `ping_url` to a job managed elsewhere. Looking up by name fails when no heartbeat or more than one " +
			"heartbeat has that name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Heartbeat ID. Conflicts with `name`.",
				Validators:          []validator.String{uuidValidator()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exact heartbeat name. Conflicts with `id`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"cron":                 computedString("Schedule of the job (UTC)."),
			"grace_seconds":        computedInt64("How late a run may check in, in seconds."),
			"team":                 computedString("Owning team label."),
			"region":               computedString("Free-text location label."),
			"tags":                 computedStringSet("Tags."),
			"escalation_policy_id": computedString("Escalation policy paged when the heartbeat is `missed`."),
			"paused":               computedBool("Whether missed runs are ignored."),
			"ping_url": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "URL the job must `POST` to on every run. It embeds the heartbeat's secret token.",
			},
			"interval_seconds": computedInt64("Expected seconds between runs, computed from `cron`."),
			"status":           computedString("Current status: `healthy`, `late` (a run did not check in), `missed` (nor did the next one: the escalation policy is paged) or `paused`."),
			"last_ping_at":     computedString("Time of the last ping (RFC 3339), null before the first one."),
			"next_expected_at": computedString("When the next ping is due (RFC 3339), null while paused."),
			"created_at":       computedString("Creation timestamp (RFC 3339)."),
		},
	}
}

func (d *heartbeatDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *heartbeatDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *heartbeatDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg heartbeatDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := cfg.ID.ValueString()
	if cfg.ID.IsNull() {
		id = d.findHeartbeatID(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	h, err := GetHeartbeat(ctx, d.client, id)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Heartbeat not found", fmt.Sprintf("No heartbeat with ID %q exists in the organization.", id))
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read heartbeat", err)
		return
	}

	state := heartbeatDataSourceModel{
		heartbeatModel: flattenHeartbeat(h),
		Status:         types.StringValue(h.Status),
		LastPingAt:     framework.StringPtr(h.LastPingAt),
		NextExpectedAt: framework.StringPtr(h.NextExpectedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findHeartbeatID resolves an exact, unique heartbeat name.
func (d *heartbeatDataSource) findHeartbeatID(ctx context.Context, name string, diags *diag.Diagnostics) string {
	heartbeats, err := ListHeartbeats(ctx, d.client)
	if err != nil {
		framework.AddAPIError(diags, "list heartbeats", err)
		return ""
	}
	var ids []string
	for _, h := range heartbeats {
		if h.Name == name {
			ids = append(ids, h.ID)
		}
	}
	switch len(ids) {
	case 0:
		diags.AddError("Heartbeat not found", fmt.Sprintf("No heartbeat is named %q.", name))
	case 1:
		return ids[0]
	default:
		diags.AddError("Several heartbeats match",
			fmt.Sprintf("%d heartbeats are named %q (IDs: %s). Look the heartbeat up by id instead.",
				len(ids), name, strings.Join(ids, ", ")))
	}
	return ""
}
