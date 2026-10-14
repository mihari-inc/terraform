package escalation

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func strPtr(s string) *string { return &s }

func TestFlattenExpandRoundTrip(t *testing.T) {
	ctx := context.Background()
	api := []Step{
		{Position: 0, DelayMinutes: 0, Methods: []string{"push", "email", "call"}, ChannelIDs: []string{"b", "a"},
			Targets: []Target{{Type: TargetUser, ID: strPtr(testUserID), Label: "Ana"}, {Type: TargetEveryone, Label: "Everyone on-call"}}},
		{Position: 1, DelayMinutes: 30, Methods: nil, ChannelIDs: nil,
			Targets: []Target{{Type: TargetSchedule, ID: strPtr(testPolicyID), Label: "Primary"}}},
	}
	list, diags := flattenSteps(api)
	if diags.HasError() {
		t.Fatalf("flatten: %v", diags)
	}
	got, diags := expandSteps(ctx, list)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}
	want := []StepInput{
		{DelayMinutes: 0, Methods: []string{"call", "email", "push"}, ChannelIDs: []string{"a", "b"},
			Targets: []TargetInput{{Type: TargetUser, ID: strPtr(testUserID)}, {Type: TargetEveryone}}},
		{DelayMinutes: 30, Methods: []string{}, ChannelIDs: []string{},
			Targets: []TargetInput{{Type: TargetSchedule, ID: strPtr(testPolicyID)}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expand = %#v\nwant     %#v", got, want)
	}
}

func TestExpandSteps_nullIsEmpty(t *testing.T) {
	got, diags := expandSteps(context.Background(), types.ListNull(stepObjectType))
	if diags.HasError() || got == nil || len(got) != 0 {
		t.Fatalf("expand(null) = %#v, %v; want a non-nil empty slice", got, diags)
	}
}

func TestStepsForState(t *testing.T) {
	if got, _ := stepsForState(types.ListNull(stepObjectType), nil); !got.IsNull() {
		t.Fatalf("unset steps + no API step = %v, want null", got)
	}
	empty := types.ListValueMust(stepObjectType, []attr.Value{})
	if got, _ := stepsForState(empty, nil); got.IsNull() || len(got.Elements()) != 0 {
		t.Fatalf("[] + no API step = %v, want []", got)
	}
	// An unset configuration still shows steps added outside Terraform (drift).
	got, _ := stepsForState(types.ListNull(stepObjectType), []Step{{Targets: []Target{{Type: TargetEveryone}}}})
	if got.IsNull() || len(got.Elements()) != 1 {
		t.Fatalf("unset steps + one API step = %v, want one step", got)
	}
}

func TestSortMethods(t *testing.T) {
	got := sortMethods([]string{"push", "email", "sms", "call"})
	if !reflect.DeepEqual(got, []string{"call", "sms", "email", "push"}) {
		t.Fatalf("sortMethods = %v", got)
	}
}

func target(typ string, id types.String) attr.Value {
	return types.ObjectValueMust(targetAttrTypes, map[string]attr.Value{
		"type": types.StringValue(typ), "id": id, "label": types.StringUnknown(),
	})
}

func stepsWith(targets ...attr.Value) types.List {
	step := types.ObjectValueMust(stepAttrTypes, map[string]attr.Value{
		"delay_minutes": types.Int64Value(0),
		"methods":       types.SetValueMust(types.StringType, []attr.Value{}),
		"channel_ids":   types.SetValueMust(types.StringType, []attr.Value{}),
		"targets":       types.ListValueMust(targetObjectType, targets),
	})
	return types.ListValueMust(stepObjectType, []attr.Value{step})
}

func TestValidateTargets(t *testing.T) {
	cases := []struct {
		name   string
		steps  types.List
		errors int
	}{
		{"user with id", stepsWith(target(TargetUser, types.StringValue(testUserID))), 0},
		{"user id not known yet", stepsWith(target(TargetUser, types.StringUnknown())), 0},
		{"user without id", stepsWith(target(TargetUser, types.StringNull())), 1},
		{"schedule without id", stepsWith(target(TargetSchedule, types.StringNull())), 1},
		{"everyone", stepsWith(target(TargetEveryone, types.StringNull())), 0},
		{"everyone with id", stepsWith(target(TargetEveryone, types.StringValue(testUserID))), 1},
		{"everyone with unknown id", stepsWith(target(TargetEveryone, types.StringUnknown())), 0},
		{"several", stepsWith(target(TargetUser, types.StringNull()), target(TargetEveryone, types.StringValue(testUserID))), 2},
		{"no steps", types.ListNull(stepObjectType), 0},
		{"unknown steps", types.ListUnknown(stepObjectType), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := validateTargets(c.steps).ErrorsCount(); got != c.errors {
				t.Fatalf("errors = %d, want %d", got, c.errors)
			}
		})
	}
}
