package oncall

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
)

func plannedSchedule(rotation string) scheduleModel {
	return scheduleModel{
		Name:         types.StringValue("Payments"),
		Color:        types.StringValue("aqua"),
		Timezone:     types.StringValue("Europe/Paris"),
		Start:        types.StringValue("2026-01-05T09:00:00+01:00"),
		RotationType: types.StringValue(rotation),
		Weekdays:     types.SetNull(types.StringType),
		ShiftMinutes: types.Int64Unknown(),
		Participants: framework.StringList([]string{"u1", "u2", "u1"}),
	}
}

func TestBuildScheduleRequestIsExplicitPerCadence(t *testing.T) {
	weekly := plannedSchedule(RotationWeekly)
	weekly.Weekdays = framework.StringSet([]string{"TH", "MO"})
	weekly.ShiftMinutes = types.Int64Null()

	daily := plannedSchedule(RotationDaily)
	daily.ShiftMinutes = types.Int64Value(DailyShiftMinutes)

	custom := plannedSchedule(RotationCustom)
	custom.ShiftMinutes = types.Int64Value(720)

	common := `"name":"Payments","color":"aqua","timezone":"Europe/Paris","anchorDate":"2026-01-05T08:00:00.000Z",`
	people := `"participants":[{"userId":"u1"},{"userId":"u2"},{"userId":"u1"}]`
	cases := map[string]struct {
		model scheduleModel
		want  string
	}{
		"weekly": {weekly, `{` + common + `"rotationType":"weekly","byDays":["MO","TH"],"shiftMinutes":null,` + people + `}`},
		"daily":  {daily, `{` + common + `"rotationType":"daily","byDays":[],"shiftMinutes":1440,` + people + `}`},
		"custom": {custom, `{` + common + `"rotationType":"custom","byDays":[],"shiftMinutes":720,` + people + `}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			body := buildScheduleRequest(context.Background(), tc.model, &diags)
			if diags.HasError() {
				t.Fatal(diags)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != tc.want {
				t.Errorf("body\n got %s\nwant %s", raw, tc.want)
			}
		})
	}
}

func TestStartFromAPI(t *testing.T) {
	const api = "2026-01-05T08:00:00.000Z"
	cases := []struct {
		name  string
		prior types.String
		tz    string
		want  string
	}{
		{"same instant keeps the offset spelling", types.StringValue("2026-01-05T09:00:00+01:00"), "UTC", "2026-01-05T09:00:00+01:00"},
		{"same instant keeps the Z spelling", types.StringValue("2026-01-05T08:00:00Z"), "Europe/Paris", "2026-01-05T08:00:00Z"},
		{"import renders in the schedule zone", types.StringNull(), "Europe/Paris", "2026-01-05T09:00:00+01:00"},
		{"import in UTC", types.StringNull(), "UTC", "2026-01-05T08:00:00Z"},
		{"drift renders the new instant", types.StringValue("2026-02-01T09:00:00+01:00"), "America/New_York", "2026-01-05T03:00:00-05:00"},
		{"unknown zone falls back to UTC", types.StringNull(), "Not/AZone", "2026-01-05T08:00:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := startFromAPI(tc.prior, api, tc.tz)
			if err != nil || got.ValueString() != tc.want {
				t.Errorf("got %q (%v), want %q", got.ValueString(), err, tc.want)
			}
		})
	}
	if _, err := startFromAPI(types.StringNull(), "yesterday", "UTC"); err == nil {
		t.Error("an unparsable API instant must be an error")
	}
}

func TestScheduleStateKeepsSemanticSpellings(t *testing.T) {
	ms := int64(720)
	s := &Schedule{
		ID: "id", Name: "Payments", Color: "aqua", Timezone: "Europe/Paris", RotationType: RotationCustom,
		ByDays: []string{}, ShiftMinutes: &ms, AnchorDate: "2026-01-05T08:00:00.000Z", HandoffTime: "09:00",
		Participants: []Participant{{UserID: "aaaa-bb", Name: "Ana"}, {UserID: "cccc", Name: "Bob"}},
		ICSURL:       "https://x/on-call/ical/t", CreatedAt: "2026-10-02T09:00:00.000Z",
	}
	prior := plannedSchedule(RotationCustom)
	prior.Timezone = types.StringValue("europe/paris")
	prior.Participants = framework.StringList([]string{"AAAA-BB", "dddd"})

	var diags diag.Diagnostics
	got := scheduleState(context.Background(), s, prior, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if got.Timezone.ValueString() != "europe/paris" {
		t.Errorf("timezone = %s", got.Timezone)
	}
	if got.Start.ValueString() != "2026-01-05T09:00:00+01:00" {
		t.Errorf("start = %s", got.Start)
	}
	if want := framework.StringList([]string{"AAAA-BB", "cccc"}); !got.Participants.Equal(want) {
		t.Errorf("participants = %s", got.Participants)
	}
	if want := framework.StringList([]string{"Ana", "Bob"}); !got.ParticipantNames.Equal(want) {
		t.Errorf("participant_names = %s", got.ParticipantNames)
	}
	if !got.Weekdays.IsNull() || got.ShiftMinutes.ValueInt64() != 720 {
		t.Errorf("cadence = %s %s", got.Weekdays, got.ShiftMinutes)
	}
}

func TestSortWeekdays(t *testing.T) {
	got := sortWeekdays([]string{"SU", "MO", "TH", "MO"})
	if len(got) != 3 || got[0] != "MO" || got[1] != "TH" || got[2] != "SU" {
		t.Errorf("got %v", got)
	}
}

func TestValidators(t *testing.T) {
	start := map[string]bool{
		"2026-01-05T09:00:00+01:00":     true,
		"2026-01-05T08:00:00Z":          true,
		"2026-01-05T08:00:00.123Z":      true,
		"2026-01-05T08:00:00.1234Z":     false,
		"2026-01-05 09:00":              false,
		"2026-01-05T09:00:00":           false,
		"2026-01-05":                    false,
		" 2026-01-05T08:00:00Z":         false,
		"2026-13-05T08:00:00Z":          false,
		"2026-01-05T09:00:00.000+01:00": true,
	}
	for v, ok := range start {
		resp := &validator.StringResponse{}
		startValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("start"), ConfigValue: types.StringValue(v)}, resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("start %q: valid=%v, diags %v", v, ok, resp.Diagnostics)
		}
	}

	zones := map[string]bool{
		"UTC": true, "Europe/Paris": true, "America/Argentina/Buenos_Aires": true,
		"Mars/Olympus": false, "": false, "Local": false, " UTC": false,
	}
	for v, ok := range zones {
		resp := &validator.StringResponse{}
		timezoneValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("timezone"), ConfigValue: types.StringValue(v)}, resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("timezone %q: valid=%v, diags %v", v, ok, resp.Diagnostics)
		}
	}
}

func TestNamePattern(t *testing.T) {
	cases := map[string]bool{
		"Payments":         true,
		"P":                true,
		"Payments primary": true,
		"line one\nline 2": true,
		" padded":          false,
		"padded ":          false,
		"trailing\n":       false,
		"\tTab":            false,
		"":                 false,
	}
	for v, ok := range cases {
		if namePattern.MatchString(v) != ok {
			t.Errorf("name %q: want valid=%v", v, ok)
		}
	}
}
