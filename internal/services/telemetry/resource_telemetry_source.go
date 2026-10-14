package telemetry

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

var (
	_ resource.ResourceWithConfigure   = (*telemetrySourceResource)(nil)
	_ resource.ResourceWithImportState = (*telemetrySourceResource)(nil)
)

// NewTelemetrySourceResource returns the mihari_telemetry_source resource.
func NewTelemetrySourceResource() resource.Resource { return &telemetrySourceResource{} }

type telemetrySourceResource struct{ client *client.Client }

type telemetrySourceModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Environment   types.String `tfsdk:"environment"`
	Signals       types.Set    `tfsdk:"signals"`
	Paused        types.Bool   `tfsdk:"paused"`
	TokenRotation types.String `tfsdk:"token_rotation"`
	Slug          types.String `tfsdk:"slug"`
	Protocols     types.Set    `tfsdk:"protocols"`
	TokenPrefix   types.String `tfsdk:"token_prefix"`
	PublicKey     types.String `tfsdk:"public_key"`
	IngestToken   types.String `tfsdk:"ingest_token"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

func (r *telemetrySourceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_telemetry_source"
}

func (r *telemetrySourceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a telemetry source: the credentials and settings through which logs, metrics " +
			"and traces reach Mihari (OTLP, Vector, Prometheus remote-write). The source has no plan quota; ingested " +
			"volume is metered (logs and traces against the logs allowance, metrics against the metrics allowance).\n\n" +
			mdDestroy + "\n\nThe ingest token is only returned by the API when the source is created or its token " +
			"rotated: see `ingest_token` and `token_rotation`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Telemetry source ID (UUID).",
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
			attrSignals: schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(defaultSignals()),
				MarkdownDescription: "Signals the source receives: one or more of `logs`, `metrics`, `traces`. " +
					"Defaults to `[\"logs\"]` (removing the attribute sets it back to that). They drive `protocols`, " +
					"the pickers of the web app and which log labels and log-derived metrics the source supports; " +
					"the ingest endpoints do not enforce them. Error events belong to `mihari_error_application`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(Signals...)),
				},
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether ingestion is paused: a paused source rejects incoming data with HTTP 403 " +
					"(reading existing data is unaffected). New sources are active (`false`). When unset, Terraform " +
					"does not manage it, so pausing the source from the web app causes no drift." + framework.UIOwnedNote,
			},
			attrTokenRotation: schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: mdTokenRotation,
			},
			"slug": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: mdSlug,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"protocols": schema.SetAttribute{
				ElementType: types.StringType,
				Computed:    true,
				MarkdownDescription: "Ingest protocols enabled by `signals`: `otlp` and `vector` for logs, `otlp` and " +
					"`prometheus` for metrics, `otlp` for traces.",
				PlanModifiers: []planmodifier.Set{keepSetUnlessChanged{dependency: path.Root(attrSignals)}},
			},
			"token_prefix": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: mdTokenPrefix,
				PlanModifiers:       []planmodifier.String{keepTokenUnlessRotated{}},
			},
			"public_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: mdPublicKey,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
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

func defaultSignals() types.Set {
	return types.SetValueMust(types.StringType, []attr.Value{types.StringValue("logs")})
}

func (r *telemetrySourceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFrom(req.ProviderData, &resp.Diagnostics)
}

// request builds the full desired state. Optional+Computed attributes
// (environment, paused) are sent only when the configuration sets them;
// signals always has a value (default ["logs"]).
func (r *telemetrySourceResource) request(ctx context.Context, plan, config telemetrySourceModel, diags *diag.Diagnostics) SourceRequest {
	body := SourceRequest{
		Name:        client.Value(plan.Name.ValueString()),
		Description: framework.NullableString(plan.Description),
		Environment: framework.OptString(config.Environment),
		Paused:      framework.OptBool(config.Paused),
	}
	signals := framework.OptStringSet(ctx, plan.Signals, false, diags)
	if values, ok := signals.Get(); ok {
		signals = client.Value(framework.SortedCopy(values))
	}
	body.Signals = signals
	return body
}

func (r *telemetrySourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config telemetrySourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.request(ctx, plan, config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	src, err := CreateSource(ctx, r.client, KindTelemetry, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "create telemetry source", err)
		return
	}
	state := telemetrySourceState(src, plan.TokenRotation, tokenFrom(src, &resp.Diagnostics, KindTelemetry.Label))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *telemetrySourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior telemetrySourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	src, err := GetSource(ctx, r.client, KindTelemetry, prior.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		framework.AddAPIError(&resp.Diagnostics, "read telemetry source", err)
		return
	}
	state := telemetrySourceState(src, prior.TokenRotation, reconcileToken(prior.IngestToken, src.TokenPrefix))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *telemetrySourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config, prior telemetrySourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.request(ctx, plan, config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	id := prior.ID.ValueString()
	src, err := UpdateSource(ctx, r.client, KindTelemetry, id, body)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "update telemetry source", err)
		return
	}

	if !rotationRequested(plan.TokenRotation, prior.TokenRotation) {
		state := telemetrySourceState(src, plan.TokenRotation, prior.IngestToken)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	// Record the applied update with the PRIOR rotation marker first: if the
	// rotation fails, the next plan asks for it again.
	partial := telemetrySourceState(src, prior.TokenRotation, prior.IngestToken)
	resp.Diagnostics.Append(resp.State.Set(ctx, &partial)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rotated, err := RotateSourceToken(ctx, r.client, KindTelemetry, id)
	if err != nil {
		framework.AddAPIError(&resp.Diagnostics, "rotate the ingest token of telemetry source", err)
		return
	}
	state := telemetrySourceState(rotated, plan.TokenRotation, tokenFrom(rotated, &resp.Diagnostics, KindTelemetry.Label))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *telemetrySourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var prior telemetrySourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := DeleteSource(ctx, r.client, KindTelemetry, prior.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		framework.AddAPIError(&resp.Diagnostics, "delete telemetry source", err)
	}
}

func (r *telemetrySourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importByUUID(ctx, KindTelemetry, req, resp)
}

// telemetrySourceState maps an API answer; the rotation marker and the
// plaintext token are not returned by GET/PATCH and come from the caller.
func telemetrySourceState(src *Source, tokenRotation, ingestToken types.String) telemetrySourceModel {
	return telemetrySourceModel{
		ID:            types.StringValue(src.ID),
		Name:          types.StringValue(src.Name),
		Description:   framework.StringPtr(src.Description),
		Environment:   types.StringValue(src.Environment),
		Signals:       framework.StringSet(src.Signals),
		Paused:        types.BoolValue(src.Paused),
		TokenRotation: tokenRotation,
		Slug:          types.StringValue(src.Slug),
		Protocols:     framework.StringSet(src.Protocols),
		TokenPrefix:   types.StringValue(src.TokenPrefix),
		PublicKey:     types.StringValue(src.PublicKey),
		IngestToken:   ingestToken,
		CreatedAt:     types.StringValue(src.CreatedAt),
	}
}
