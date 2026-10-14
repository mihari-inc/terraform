package notification

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure        = (*channelResource)(nil)
	_ resource.ResourceWithImportState      = (*channelResource)(nil)
	_ resource.ResourceWithConfigValidators = (*channelResource)(nil)
)

// uuidPattern is the shape of a channel ID (what the API's ParseUUIDPipe accepts).
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewNotificationChannelResource returns the mihari_notification_channel resource.
func NewNotificationChannelResource() resource.Resource { return &channelResource{} }

type channelResource struct{ client *client.Client }

func (r *channelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_channel"
}

func (r *channelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A notification channel: an email address, a webhook or a Slack incoming webhook that " +
			"escalation policy steps post alerts to (`mihari_escalation_policy` `steps[].channel_ids`). Routing is " +
			"explicit: a channel receives nothing until a step lists it.\n\n" +
			"Set exactly the destination attribute matching `type`: `email` for `email`, `url` for `webhook`, " +
			"`slack_webhook_url` for `slack`. Changing `type` replaces the channel (new ID); escalation policies that " +
			"reference it through `mihari_notification_channel.<name>.id` are updated in the same apply.\n\n" +
			"~> **Secrets in state.** A webhook or Slack URL is the credential of the endpoint. Both are `Sensitive` " +
			"(hidden from plan output) but stored in the Terraform state, as the API returns them for drift " +
			"detection: protect the state accordingly.\n\n" +
			"-> Deleting a channel (here or in the web UI) also removes it from every escalation policy step: the " +
			"policies then show drift on their `channel_ids` until the next apply.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Channel ID (UUID). Use it in escalation policy steps (`channel_ids`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Display name, 1 to 255 characters, without leading or trailing whitespace. " +
					"Names are not unique on the platform; the `mihari_notification_channel` data source refuses " +
					"to look up an ambiguous name.",
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, 255),
					trimmedValidator{},
				},
			},
			"type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Channel kind: `email`, `webhook` (JSON POST of the alert to `url`) or `slack` " +
					"(Slack incoming webhook). The platform does not allow changing it: a new value **replaces** the " +
					"channel.",
				Validators:    []validator.String{stringvalidator.OneOf(TypeEmail, TypeWebhook, TypeSlack)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"enabled": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
				MarkdownDescription: "Whether alerts are delivered to this channel. Defaults to `true`; a disabled " +
					"channel stays linked to its escalation steps but is skipped when they fire. Disabling it in the " +
					"web UI shows as drift unless this attribute says `false`.",
			},
			attrEmail: schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Recipient address. Required when `type = \"email\"`, must be unset otherwise. " +
					"Compared case-insensitively with the API's value.",
				Validators: []validator.String{emailValidator{}},
			},
			attrURL: schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Endpoint that receives a JSON POST per alert. Required when " +
					"`type = \"webhook\"`, must be unset otherwise. Must be a public `https://` URL without " +
					"credentials: the platform resolves the host and refuses private, loopback and link-local " +
					"addresses (HTTP 400 at apply). Sensitive.",
				Validators: []validator.String{httpsURLValidator{}},
			},
			attrSlackWebhookURL: schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Slack [incoming webhook](https://api.slack.com/messaging/webhooks) URL " +
					"(`https://hooks.slack.com/services/…`). Required when `type = \"slack\"`, must be unset " +
					"otherwise. The URL is the credential of the webhook: it is Sensitive and must be a public " +
					"`https://` URL.",
				Validators: []validator.String{httpsURLValidator{}},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation timestamp (RFC 3339, UTC).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *channelResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot(attrEmail),
			path.MatchRoot(attrURL),
			path.MatchRoot(attrSlackWebhookURL),
		),
		destinationValidator{},
	}
}

func (r *channelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *channelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ch, err := CreateChannel(ctx, r.client, CreateChannelRequest{
		Name:    plan.Name.ValueString(),
		Type:    plan.Type.ValueString(),
		Enabled: framework.OptBool(plan.Enabled),
		Config:  configFor(plan),
	})
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create notification channel", err)
		return
	}

	state := modelFromAPI(ch, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *channelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior channelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ch, err := GetChannel(ctx, r.client, prior.ID.ValueString())
	if client.IsNotFound(err) {
		tflog.Warn(ctx, "Notification channel no longer exists, removing it from the state", map[string]any{
			"id": prior.ID.ValueString(),
		})
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "read notification channel", err)
		return
	}

	state := modelFromAPI(ch, prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *channelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Full desired state; `type` is never sent (RequiresReplace).
	ch, err := UpdateChannel(ctx, r.client, prior.ID.ValueString(), UpdateChannelRequest{
		Name:    plan.Name.ValueString(),
		Enabled: framework.OptBool(plan.Enabled),
		Config:  configFor(plan),
	})
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update notification channel", err)
		return
	}

	state := modelFromAPI(ch, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *channelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state channelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := DeleteChannel(ctx, r.client, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete notification channel", err)
	}
}

func (r *channelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !uuidPattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the ID (a UUID) of a notification channel, got %q.", req.ID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
