package telemetry

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure   = (*errorApplicationResource)(nil)
	_ resource.ResourceWithImportState = (*errorApplicationResource)(nil)
)

// NewErrorApplicationResource returns the mihari_error_application resource.
func NewErrorApplicationResource() resource.Resource { return &errorApplicationResource{} }

type errorApplicationResource struct{ client *client.Client }

type errorApplicationModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Environment   types.String `tfsdk:"environment"`
	Platform      types.String `tfsdk:"platform"`
	Paused        types.Bool   `tfsdk:"paused"`
	TokenRotation types.String `tfsdk:"token_rotation"`
	Slug          types.String `tfsdk:"slug"`
	PublicKey     types.String `tfsdk:"public_key"`
	DSN           types.String `tfsdk:"dsn"`
	TokenPrefix   types.String `tfsdk:"token_prefix"`
	IngestToken   types.String `tfsdk:"ingest_token"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

func (r *errorApplicationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_error_application"
}

func (r *errorApplicationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an error-tracking application: a Sentry-compatible project. Point any Sentry " +
			"SDK at its `dsn` to send errors to Mihari. Error events are metered against the organization's error " +
			"events allowance; there is no quota on the number of applications.\n\n" + mdDestroy,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Error application ID (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name, 1–255 characters, without leading or trailing whitespace. Not unique.",
				Validators:          nameValidators(),
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: mdDescription,
				Validators:          trimmedValidators(),
			},
			"environment": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: mdEnvironment,
				Validators:          trimmedValidators(),
			},
			"platform": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "SDK platform of the application, one of `" + strings.Join(Platforms, "`, `") +
					"`. Updated in place.",
				Validators: []validator.String{stringvalidator.OneOf(Platforms...)},
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether ingestion is paused: a paused application rejects events with HTTP 403 " +
					"(existing issues stay readable). New applications are active (`false`). When unset, Terraform " +
					"does not manage it, so pausing the application from the web app causes no drift." +
					framework.UIOwnedNote,
			},
			attrTokenRotation: schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: mdTokenRotation + " Sentry SDKs authenticate with the DSN, not with this token.",
			},
			"slug": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: mdSlug,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"public_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: mdPublicKey + " It is the key embedded in `dsn`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"dsn": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Sentry-compatible DSN to configure in the Sentry SDK " +
					"(`https://<public_key>@<host>/v1/ingest/sentry/<project>`). **Sensitive**: its public key " +
					"authenticates every Mihari ingest route. It does not change when the ingest token is rotated; " +
					"it is derived from the platform's public URL, so a change of that URL shows up on refresh.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"token_prefix": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: mdTokenPrefix,
				PlanModifiers:       []planmodifier.String{keepTokenUnlessRotated{}},
			},
			"ingest_token": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: mdIngestToken,
				PlanModifiers:       []planmodifier.String{keepTokenUnlessRotated{}},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: mdCreatedAt,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *errorApplicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

// request builds the full desired state; environment and paused are sent only
// when the configuration sets them. Signals are fixed by the API (["errors"]).
func (r *errorApplicationResource) request(plan, config errorApplicationModel) SourceRequest {
	return SourceRequest{
		Name:        client.Value(plan.Name.ValueString()),
		Description: framework.NullableString(plan.Description),
		Environment: framework.OptString(config.Environment),
		Platform:    client.Value(plan.Platform.ValueString()),
		Paused:      framework.OptBool(config.Paused),
	}
}

func (r *errorApplicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config errorApplicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	src, err := CreateSource(ctx, r.client, KindErrorApp, r.request(plan, config))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create error application", err)
		return
	}
	state := errorApplicationState(src, plan.TokenRotation, tokenFrom(src, &resp.Diagnostics, KindErrorApp.Label))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *errorApplicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior errorApplicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	src, err := GetSource(ctx, r.client, KindErrorApp, prior.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		framework.AddAPIError(&resp.Diagnostics, "read error application", err)
		return
	}
	state := errorApplicationState(src, prior.TokenRotation, reconcileToken(prior.IngestToken, src.TokenPrefix))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *errorApplicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config, prior errorApplicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := prior.ID.ValueString()
	src, err := UpdateSource(ctx, r.client, KindErrorApp, id, r.request(plan, config))
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update error application", err)
		return
	}

	if !rotationRequested(plan.TokenRotation, prior.TokenRotation) {
		state := errorApplicationState(src, plan.TokenRotation, prior.IngestToken)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	// Record the applied update with the PRIOR rotation marker first: if the
	// rotation fails, the next plan asks for it again.
	partial := errorApplicationState(src, prior.TokenRotation, prior.IngestToken)
	resp.Diagnostics.Append(resp.State.Set(ctx, &partial)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rotated, err := RotateSourceToken(ctx, r.client, KindErrorApp, id)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "rotate the ingest token of error application", err)
		return
	}
	state := errorApplicationState(rotated, plan.TokenRotation, tokenFrom(rotated, &resp.Diagnostics, KindErrorApp.Label))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *errorApplicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var prior errorApplicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteSource(ctx, r.client, KindErrorApp, prior.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete error application", err)
	}
}

func (r *errorApplicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByUUID(ctx, KindErrorApp, req, resp)
}

// errorApplicationState maps an API answer; the rotation marker and the
// plaintext token are not returned by GET/PATCH and come from the caller.
func errorApplicationState(src *Source, tokenRotation, ingestToken types.String) errorApplicationModel {
	return errorApplicationModel{
		ID:            types.StringValue(src.ID),
		Name:          types.StringValue(src.Name),
		Description:   framework.StringPtr(src.Description),
		Environment:   types.StringValue(src.Environment),
		Platform:      framework.StringPtr(src.Platform),
		Paused:        types.BoolValue(src.Paused),
		TokenRotation: tokenRotation,
		Slug:          types.StringValue(src.Slug),
		PublicKey:     types.StringValue(src.PublicKey),
		DSN:           framework.StringPtr(src.DSN),
		TokenPrefix:   types.StringValue(src.TokenPrefix),
		IngestToken:   ingestToken,
		CreatedAt:     types.StringValue(src.CreatedAt),
	}
}
