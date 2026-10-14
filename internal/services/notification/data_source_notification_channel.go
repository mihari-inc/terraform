package notification

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ datasource.DataSourceWithConfigure        = (*channelDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*channelDataSource)(nil)
)

// NewNotificationChannelDataSource returns the mihari_notification_channel data source.
func NewNotificationChannelDataSource() datasource.DataSource { return &channelDataSource{} }

type channelDataSource struct{ client *client.Client }

func (d *channelDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_channel"
}

func (d *channelDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing notification channel by `id` or by `name` (exactly one), e.g. a " +
			"channel created in the web UI, to reference it from an escalation policy step (`channel_ids`). " +
			"Channel names are not unique: a lookup by a name that several channels share fails and asks for " +
			"the `id` instead.\n\n" +
			"~> `url` and `slack_webhook_url` are credentials. They are Sensitive but end up in the state.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Channel ID (UUID). Set either `id` or `name`.",
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exact (case-sensitive) channel name. Set either `id` or `name`; fails when no channel or more than one channel has this name.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`email`, `webhook` or `slack`.",
			},
			"enabled": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether alerts are delivered to the channel.",
			},
			attrEmail: schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Recipient address of an `email` channel; null for other types.",
			},
			attrURL: schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Endpoint of a `webhook` channel; null for other types. Sensitive.",
			},
			attrSlackWebhookURL: schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Slack incoming webhook URL of a `slack` channel; null for other types. Sensitive.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339, UTC).",
			},
		},
	}
}

func (d *channelDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *channelDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *channelDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg channelModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var ch *Channel
	if known(cfg.ID) {
		ch = d.byID(ctx, cfg.ID.ValueString(), resp)
	} else {
		ch = d.byName(ctx, cfg.Name.ValueString(), resp)
	}
	if ch == nil {
		return
	}

	state := modelFromAPI(ch, channelModel{})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (d *channelDataSource) byID(ctx context.Context, id string, resp *datasource.ReadResponse) *Channel {
	ch, err := GetChannel(ctx, d.client, id)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "Notification channel not found",
			fmt.Sprintf("No notification channel with ID %q exists in the organization of the API token.", id))
		return nil
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read notification channel", err)
		return nil
	}
	return ch
}

func (d *channelDataSource) byName(ctx context.Context, name string, resp *datasource.ReadResponse) *Channel {
	channels, err := ListChannels(ctx, d.client, name)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "list notification channels", err)
		return nil
	}

	// Re-filter exactly: the result must not depend on how loosely the
	// server matches `?name=`.
	var matches []Channel
	for _, ch := range channels {
		if ch.Name == name {
			matches = append(matches, ch)
		}
	}

	switch len(matches) {
	case 1:
		return &matches[0]
	case 0:
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Notification channel not found",
			fmt.Sprintf("No notification channel is named %q in the organization of the API token.", name))
	default:
		ids := make([]string, 0, len(matches))
		for _, ch := range matches {
			ids = append(ids, ch.ID)
		}
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous notification channel name",
			fmt.Sprintf("%d notification channels are named %q (IDs: %s). Channel names are not unique: look the "+
				"channel up by id instead, or rename the duplicates.", len(matches), name, strings.Join(ids, ", ")))
	}
	return nil
}
