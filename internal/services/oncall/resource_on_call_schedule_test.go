package oncall_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/oncall"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/oncall/oncallfake"
)

const addr = "mihari_on_call_schedule.test"

func domain() acctest.Domain {
	return acctest.Domain{
		Resources:   oncall.Resources(),
		DataSources: oncall.DataSources(),
		Fakes:       []func(*acctest.FakeAPI){oncallfake.Register},
	}
}

// members declares data.mihari_member.me (and .second when the environment
// has a second active member).
func members(env *acctest.Env) string {
	out := fmt.Sprintf("data \"mihari_member\" \"me\" {\n  email = %q\n}\n", env.UserEmail())
	if second := env.SecondUserEmail(); second != "" {
		out += fmt.Sprintf("data \"mihari_member\" \"second\" {\n  email = %q\n}\n", second)
	}
	return out
}

// schedule renders a mihari_on_call_schedule "test" with the given body.
func schedule(env *acctest.Env, body string) string {
	return members(env) + "resource \"mihari_on_call_schedule\" \"test\" {\n" + body + "\n}\n"
}

func checkDestroyed(env *acctest.Env) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "mihari_on_call_schedule" {
				continue
			}
			_, err := oncall.GetSchedule(context.Background(), env.Client, rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("on-call schedule %s still exists", rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

func str(path string, want string) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(addr, tfjsonpath.New(path), knownvalue.StringExact(want))
}

func TestOnCallScheduleResource_lifecycle(t *testing.T) {
	env := acctest.New(t, domain())
	name := acctest.RandomName("oncall")
	hasSecond := env.SecondUserEmail() != ""

	rotationOf3 := "[data.mihari_member.me.user_id]"
	if hasSecond {
		rotationOf3 = "[data.mihari_member.me.user_id, data.mihari_member.second.user_id, data.mihari_member.me.user_id]"
	}

	customChecks := []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
		plancheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Int64Exact(720)),
		plancheck.ExpectUnknownValue(addr, tfjsonpath.New("handoff_time")),
	}
	customState := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Int64Exact(720)),
		str("timezone", "America/New_York"),
		str("handoff_time", "03:00"),
		str("start", "2026-01-05T08:00:00Z"),
	}
	if hasSecond {
		customChecks = append(customChecks, plancheck.ExpectUnknownValue(addr, tfjsonpath.New("participant_names")))
		customState = append(customState,
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("participants"), knownvalue.ListSizeExact(3)),
			statecheck.CompareValuePairs(addr, tfjsonpath.New("participants").AtSliceIndex(1),
				"data.mihari_member.second", tfjsonpath.New("user_id"), compare.ValuesSame()),
			statecheck.CompareValuePairs(addr, tfjsonpath.New("participants").AtSliceIndex(2),
				"data.mihari_member.me", tfjsonpath.New("user_id"), compare.ValuesSame()),
		)
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				// Weekly rotation, defaults for color; start spelled with an offset.
				Config: schedule(env, `
  name          = "`+name+`"
  timezone      = "Europe/Paris"
  start         = "2026-01-05T09:00:00+01:00"
  rotation_type = "weekly"
  weekdays      = ["TH", "MO"]
  participants  = [data.mihari_member.me.user_id]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringExact("aqua")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Null()),
					plancheck.ExpectUnknownValue(addr, tfjsonpath.New("ics_url")),
					plancheck.ExpectSensitiveValue(addr, tfjsonpath.New("ics_url")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.NotNull()),
					str("name", name),
					str("color", "aqua"),
					str("timezone", "Europe/Paris"),
					// The API answers 2026-01-05T08:00:00.000Z: the configured spelling is kept.
					str("start", "2026-01-05T09:00:00+01:00"),
					str("rotation_type", "weekly"),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("weekdays"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("MO"), knownvalue.StringExact("TH"),
					})),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Null()),
					str("handoff_time", "09:00"),
					statecheck.CompareValuePairs(addr, tfjsonpath.New("participants").AtSliceIndex(0),
						"data.mihari_member.me", tfjsonpath.New("user_id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("participant_names"), knownvalue.ListSizeExact(1)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("ics_url"), knownvalue.StringRegexp(regexp.MustCompile(`/on-call/ical/`))),
					statecheck.ExpectSensitiveValue(addr, tfjsonpath.New("ics_url")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
			},
			{
				// The import spells start in the schedule's time zone: identical state.
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// In place: rename, recolor, switch to daily, respell start (same instant).
				Config: schedule(env, `
  name          = "`+name+`-daily"
  color         = "violet"
  timezone      = "Europe/Paris"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "daily"
  participants  = [data.mihari_member.me.user_id]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Int64Exact(1440)),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("weekdays"), knownvalue.Null()),
					// Same instant, same zone: the derived values stay known.
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("handoff_time"), knownvalue.StringExact("09:00")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("participant_names"), knownvalue.ListSizeExact(1)),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.NotNull()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					str("name", name+"-daily"),
					str("color", "violet"),
					str("rotation_type", "daily"),
					str("start", "2026-01-05T08:00:00Z"),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("weekdays"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Int64Exact(1440)),
				},
			},
			{
				// Custom 12-hour shifts in another zone, weighted rotation.
				Config: schedule(env, `
  name          = "`+name+`-daily"
  color         = "violet"
  timezone      = "America/New_York"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "custom"
  shift_minutes = 720
  participants  = `+rotationOf3),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: customChecks},
				ConfigStateChecks: customState,
			},
			{
				// Back to weekly: shift_minutes is cleared (sent as an explicit null).
				Config: schedule(env, `
  name          = "`+name+`-daily"
  color         = "violet"
  timezone      = "America/New_York"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "weekly"
  weekdays      = ["FR"]
  participants  = [data.mihari_member.me.user_id]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Null()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("shift_minutes"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("weekdays"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("FR"),
					})),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("participants"), knownvalue.ListSizeExact(1)),
				},
			},
		},
	})
}

func TestOnCallScheduleResource_clearOptional(t *testing.T) {
	env := acctest.New(t, domain())
	name := acctest.RandomName("oncall")
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: schedule(env, `
  name          = "`+name+`"
  color         = "coral"
  timezone      = "Asia/Tokyo"
  start         = "2026-03-01T09:30:00+09:00"
  rotation_type = "custom"
  shift_minutes = 480
  participants  = [data.mihari_member.me.user_id]`),
				ConfigStateChecks: []statecheck.StateCheck{
					str("color", "coral"),
					str("timezone", "Asia/Tokyo"),
					str("handoff_time", "09:30"),
				},
			},
			{
				// Removing color and timezone resets them to their defaults.
				Config: schedule(env, `
  name          = "`+name+`"
  start         = "2026-03-01T09:30:00+09:00"
  rotation_type = "custom"
  shift_minutes = 480
  participants  = [data.mihari_member.me.user_id]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringExact("aqua")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("timezone"), knownvalue.StringExact("UTC")),
					plancheck.ExpectUnknownValue(addr, tfjsonpath.New("handoff_time")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					str("color", "aqua"),
					str("timezone", "UTC"),
					str("handoff_time", "00:30"),
					str("start", "2026-03-01T09:30:00+09:00"),
				},
			},
		},
	})
}

func TestOnCallScheduleResource_outOfBand(t *testing.T) {
	env := acctest.New(t, domain())
	name := acctest.RandomName("oncall")
	config := schedule(env, `
  name          = "`+name+`"
  timezone      = "Europe/Paris"
  start         = "2026-01-05T09:00:00+01:00"
  rotation_type = "weekly"
  weekdays      = ["MO"]
  participants  = [data.mihari_member.me.user_id]`)
	var id string
	captureID := resource.TestCheckResourceAttrWith(addr, "id", func(v string) error {
		id = v
		return nil
	})
	ctx := context.Background()

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config, Check: captureID},
			{
				// Edited in the web UI: renamed and re-anchored. The plan restores it.
				PreConfig: func() {
					_, err := oncall.UpdateSchedule(ctx, env.Client, id, oncall.ScheduleRequest{
						Name:       client.Value(name + "-ui"),
						AnchorDate: client.Value("2026-02-02T07:30:00.000Z"),
					})
					if err != nil {
						t.Fatalf("out-of-band update: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("start"), knownvalue.StringExact("2026-01-05T09:00:00+01:00")),
					plancheck.ExpectUnknownValue(addr, tfjsonpath.New("handoff_time")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					str("name", name),
					str("start", "2026-01-05T09:00:00+01:00"),
					str("handoff_time", "09:00"),
				},
			},
			{
				// Deleted outside Terraform: the refresh drops it and the plan recreates it.
				PreConfig: func() {
					if err := oncall.DeleteSchedule(ctx, env.Client, id); err != nil {
						t.Fatalf("out-of-band delete: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

func TestOnCallScheduleResource_importErrors(t *testing.T) {
	env := acctest.New(t, domain())
	config := schedule(env, `
  name          = "`+acctest.RandomName("oncall")+`"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "daily"
  participants  = [data.mihari_member.me.user_id]`)
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config},
			{
				ResourceName:  addr,
				ImportState:   true,
				ImportStateId: "not-a-uuid",
				ExpectError:   expectError(`Invalid import ID`),
			},
			{
				ResourceName:  addr,
				ImportState:   true,
				ImportStateId: "11111111-1111-4111-8111-111111111111",
				ExpectError:   expectError(`Cannot import non-existent remote object`),
			},
		},
	})
}

func TestOnCallScheduleResource_validation(t *testing.T) {
	env := acctest.New(t, domain())
	const user = `"00000000-0000-4000-9000-000000000001"`
	cfg := func(body string) string {
		return "resource \"mihari_on_call_schedule\" \"test\" {\n  name = \"validation\"\n" + body + "\n}\n"
	}
	base := func(extra string) string {
		return cfg(`  start = "2026-01-05T08:00:00Z"
  participants = [` + user + `]
` + extra)
	}
	cases := []struct {
		config string
		err    string
	}{
		{base(`rotation_type = "weekly"`), `Missing weekdays`},
		{base(`rotation_type = "weekly"
weekdays = ["MO"]
shift_minutes = 60`), `Unexpected shift_minutes`},
		{base(`rotation_type = "daily"
weekdays = ["MO"]`), `Unexpected weekdays`},
		{base(`rotation_type = "daily"
shift_minutes = 720`), `Invalid shift_minutes`},
		{base(`rotation_type = "custom"`), `Missing shift_minutes`},
		{base(`rotation_type = "custom"
shift_minutes = 60
weekdays = ["MO"]`), `Unexpected weekdays`},
		{base(`rotation_type = "custom"
shift_minutes = 10`), `between 15 and 525600`},
		{base(`rotation_type = "hourly"`), `value must be one of`},
		{base(`rotation_type = "weekly"
weekdays = ["XX"]`), `value must be one of`},
		{base(`rotation_type = "weekly"
weekdays = []`), `set must contain at least 1 elements`},
		{base(`rotation_type = "daily"
color = "pink"`), `value must be one of`},
		{base(`rotation_type = "daily"
timezone = "Mars/Olympus_Mons"`), `Invalid timezone`},
		{cfg(`start = "2026-01-05 09:00"
rotation_type = "daily"
participants = [` + user + `]`), `Invalid start`},
		{cfg(`start = "2026-01-05T09:00:00.0001Z"
rotation_type = "daily"
participants = [` + user + `]`), `sub-millisecond`},
		{cfg(`start = "2026-01-05T09:00:00Z"
rotation_type = "daily"
participants = []`), `list must contain at least 1 elements`},
		{cfg(`start = "2026-01-05T09:00:00Z"
rotation_type = "daily"
participants = ["alice@example.com"]`), `must be a user ID`},
		{strings.Replace(base(`rotation_type = "daily"`), `"validation"`, `" padded "`, 1), `must not start or end with whitespace`},
	}
	steps := make([]resource.TestStep, 0, len(cases))
	for _, tc := range cases {
		steps = append(steps, resource.TestStep{Config: tc.config, PlanOnly: true, ExpectError: expectError(tc.err)})
	}
	env.Test(resource.TestCase{Steps: steps})
}

func TestOnCallScheduleResource_apiRejectsParticipant(t *testing.T) {
	env := acctest.New(t, domain())
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{{
			// Well-formed, but not the user ID of an active member.
			Config: `
resource "mihari_on_call_schedule" "test" {
  name          = "` + acctest.RandomName("oncall") + `"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "daily"
  participants  = ["11111111-1111-4111-8111-111111111111"]
}`,
			ExpectError: expectError(`(?s)Unable to create on-call schedule.*HTTP 400.*11111111-1111-4111-8111-111111111111`),
		}},
	})
}

func TestOnCallScheduleResource_deleteWhileReferenced(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("simulates an escalation policy reference through the fake")
	}
	env := acctest.New(t, domain())
	referenced := false
	env.Fake.RegisterReferrer(func(kind, _ string) []string {
		if referenced && kind == "on_call_schedule" {
			return []string{"Payments escalation"}
		}
		return nil
	})
	config := schedule(env, `
  name          = "`+acctest.RandomName("oncall")+`"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "daily"
  participants  = [data.mihari_member.me.user_id]`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:   func() { env.Fake.Do(func() { referenced = true }) },
				Config:      members(env),
				ExpectError: expectError(`(?s)Unable to delete on-call schedule.*HTTP 409.*used by escalation policies: Payments escalation`),
			},
			{
				PreConfig: func() { env.Fake.Do(func() { referenced = false }) },
				Config:    members(env),
			},
		},
	})
}

// Cadence attributes computed from other resources are unknown when the
// configuration is validated: the rules are enforced again at apply, before
// any API call, instead of failing with an inconsistent result.
func TestOnCallScheduleResource_cadenceKnownOnlyAtApply(t *testing.T) {
	env := acctest.New(t, domain())
	name := acctest.RandomName("oncall")
	config := func(rotation, extra string) string {
		return members(env) + `
resource "terraform_data" "cadence" {
  input = { days = ["MO"], minutes = 60 }
}

resource "mihari_on_call_schedule" "test" {
  name          = "` + name + `"
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "` + rotation + `"
  participants  = [data.mihari_member.me.user_id]
` + extra + `
}
`
	}
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      config("daily", `weekdays = terraform_data.cadence.output.days`),
				ExpectError: expectError(`Unexpected weekdays`),
			},
			{
				Config:      config("weekly", "weekdays = [\"MO\"]\nshift_minutes = terraform_data.cadence.output.minutes"),
				ExpectError: expectError(`Unexpected shift_minutes`),
			},
			{
				// Known-at-apply values that satisfy the rules apply cleanly.
				Config: config("weekly", `weekdays = terraform_data.cadence.output.days`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("weekdays"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("MO"),
					})),
				},
			},
		},
	})
}
