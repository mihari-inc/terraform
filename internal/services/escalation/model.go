package escalation

import (
	"context"
	"fmt"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

// ── Terraform models ───────────────────────────────────────────────────────

type stepModel struct {
	DelayMinutes types.Int64 `tfsdk:"delay_minutes"`
	Methods      types.Set   `tfsdk:"methods"`
	ChannelIDs   types.Set   `tfsdk:"channel_ids"`
	Targets      types.List  `tfsdk:"targets"`
}

type targetModel struct {
	Type  types.String `tfsdk:"type"`
	ID    types.String `tfsdk:"id"`
	Label types.String `tfsdk:"label"`
}

var targetAttrTypes = map[string]attr.Type{
	"type":  types.StringType,
	"id":    types.StringType,
	"label": types.StringType,
}

var targetObjectType = types.ObjectType{AttrTypes: targetAttrTypes}

var stepAttrTypes = map[string]attr.Type{
	"delay_minutes": types.Int64Type,
	"methods":       types.SetType{ElemType: types.StringType},
	"channel_ids":   types.SetType{ElemType: types.StringType},
	"targets":       types.ListType{ElemType: targetObjectType},
}

var stepObjectType = types.ObjectType{AttrTypes: stepAttrTypes}

// ── validators shared by the schemas ───────────────────────────────────────

// uuidRE matches the canonical, lower-case form the API answers (Postgres
// uuid columns). An upper-case id in the configuration would come back
// lower-cased and fail the apply with an inconsistent result.
var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// trimmedRE rejects leading/trailing whitespace: the API trims names, which
// would make the applied value differ from the configuration. (The empty
// string is left to the length validator.)
var trimmedRE = regexp.MustCompile(`^(?:\S(?:[\s\S]*\S)?)?$`)

func uuidValidator() validator.String {
	return stringvalidator.RegexMatches(uuidRE, "must be a UUID in lower-case canonical form")
}

func nameValidators() []validator.String {
	return []validator.String{
		stringvalidator.UTF8LengthBetween(1, maxNameLength),
		stringvalidator.RegexMatches(trimmedRE, "must not start or end with whitespace"),
	}
}

// ── API → Terraform ────────────────────────────────────────────────────────

// flattenSteps maps the API steps (position order) to the `steps` list.
func flattenSteps(steps []Step) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, len(steps))
	for _, s := range steps {
		targets := make([]attr.Value, 0, len(s.Targets))
		for _, t := range s.Targets {
			obj, d := types.ObjectValue(targetAttrTypes, map[string]attr.Value{
				"type":  types.StringValue(t.Type),
				"id":    framework.StringPtr(t.ID),
				"label": types.StringValue(t.Label),
			})
			diags.Append(d...)
			targets = append(targets, obj)
		}
		targetList, d := types.ListValue(targetObjectType, targets)
		diags.Append(d...)

		obj, d := types.ObjectValue(stepAttrTypes, map[string]attr.Value{
			"delay_minutes": types.Int64Value(s.DelayMinutes),
			"methods":       framework.StringSet(s.Methods),
			"channel_ids":   framework.StringSet(s.ChannelIDs),
			"targets":       targetList,
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(stepObjectType, elems)
	diags.Append(d...)
	return list, diags
}

// stepsForState keeps an unset `steps` null when the policy has no step, so
// a configuration without `steps` does not fight the API's `[]`.
func stepsForState(prior types.List, steps []Step) (types.List, diag.Diagnostics) {
	if len(steps) == 0 && prior.IsNull() {
		return types.ListNull(stepObjectType), nil
	}
	return flattenSteps(steps)
}

// ── Terraform → API ────────────────────────────────────────────────────────

// expandSteps builds the full step list sent on create and on every update.
// A null `steps` is sent as [] (the policy has no step).
func expandSteps(ctx context.Context, steps types.List) ([]StepInput, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []StepInput{}
	if steps.IsNull() || steps.IsUnknown() {
		return out, diags
	}
	for i, elem := range steps.Elements() {
		var step stepModel
		diags.Append(objectAs(ctx, elem, &step, path.Root("steps").AtListIndex(i))...)
		if diags.HasError() {
			return nil, diags
		}
		in := StepInput{
			DelayMinutes: step.DelayMinutes.ValueInt64(), // null/unknown → 0, the schema default
			Methods:      sortMethods(setStrings(ctx, step.Methods, &diags)),
			ChannelIDs:   sortedStrings(setStrings(ctx, step.ChannelIDs, &diags)),
			Targets:      []TargetInput{},
		}
		for j, telem := range step.Targets.Elements() {
			var target targetModel
			diags.Append(objectAs(ctx, telem, &target, path.Root("steps").AtListIndex(i).AtName("targets").AtListIndex(j))...)
			if diags.HasError() {
				return nil, diags
			}
			in.Targets = append(in.Targets, expandTarget(target))
		}
		out = append(out, in)
	}
	return out, diags
}

func expandTarget(t targetModel) TargetInput {
	in := TargetInput{Type: t.Type.ValueString()}
	if in.Type != TargetEveryone && !t.ID.IsNull() && !t.ID.IsUnknown() {
		id := t.ID.ValueString()
		in.ID = &id
	}
	return in
}

// objectAs decodes one known list element into target.
func objectAs(ctx context.Context, v attr.Value, target any, at path.Path) diag.Diagnostics {
	var diags diag.Diagnostics
	obj, ok := v.(types.Object)
	if !ok {
		diags.AddAttributeError(at, "Unexpected value type",
			fmt.Sprintf("Expected an object, got %T. This is a bug in the provider, please report it.", v))
		return diags
	}
	if obj.IsNull() || obj.IsUnknown() {
		diags.AddAttributeError(at, "Incomplete value",
			"The value is null or not known yet; it must be known when the escalation policy is written.")
		return diags
	}
	diags.Append(obj.As(ctx, target, basetypes.ObjectAsOptions{})...)
	return diags
}

// setStrings returns the elements of a string set ([] when null or unknown).
func setStrings(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	return out
}

// sortedStrings returns a sorted copy, never nil (sent as [], not null).
func sortedStrings(values []string) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	return out
}

// sortMethods orders methods like the API does (call, sms, email, push), so
// requests are deterministic.
func sortMethods(methods []string) []string {
	rank := make(map[string]int, len(notificationMethods))
	for i, m := range notificationMethods {
		rank[m] = i
	}
	out := append([]string{}, methods...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, iok := rank[out[i]]
		rj, jok := rank[out[j]]
		if !iok || !jok {
			return iok && !jok
		}
		return ri < rj
	})
	return out
}
