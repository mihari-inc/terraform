package uptime_test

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
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime/uptimefake"
)

const heartbeatAddr = "mihari_heartbeat.test"

func heartbeatConfig(name, cron string, lines ...string) string {
	return fmt.Sprintf(`
resource "mihari_heartbeat" "test" {
  name = %q
  cron = %q
  %s
}
`, name, cron, strings.Join(lines, "\n  "))
}

// expectScheduleSets checks how many writes carried `cron` (fake only): an
// update that does not change the schedule must not reset it.
func expectScheduleSets(env *acctest.Env, id *string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if env.Real {
			return nil
		}
		got := -1
		env.Fake.Do(func() {
			if h := uptimefake.Heartbeats(env.Fake).Get(*id); h != nil {
				got = h.ScheduleSets
			}
		})
		if got != want {
			return fmt.Errorf("the schedule of heartbeat %s was set %d times, want %d", *id, got, want)
		}
		return nil
	}
}

func expectHeartbeat(attr string, check knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New(attr), check)
}

func TestHeartbeatResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	samePingURL := statecheck.CompareValue(compare.ValuesSame())
	var id string

	full := heartbeatConfig(name+"-renamed", "0 2 * * *",
		`grace_seconds = 600`,
		`team          = "billing"`,
		`region        = "global"`,
		`tags          = ["nightly", "billing"]`,
		`paused        = true`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: heartbeatConfig(name, "*/15 * * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionCreate),
					plancheck.ExpectUnknownValue(heartbeatAddr, tfjsonpath.New("ping_url")),
					plancheck.ExpectSensitiveValue(heartbeatAddr, tfjsonpath.New("ping_url")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(heartbeatAddr, tfjsonpath.New("id")),
					samePingURL.AddStateValue(heartbeatAddr, tfjsonpath.New("ping_url")),
					expectHeartbeat("name", knownvalue.StringExact(name)),
					expectHeartbeat("cron", knownvalue.StringExact("*/15 * * * *")),
					expectHeartbeat("grace_seconds", knownvalue.Int64Exact(120)),
					expectHeartbeat("interval_seconds", knownvalue.Int64Exact(900)),
					expectHeartbeat("team", knownvalue.Null()),
					expectHeartbeat("region", knownvalue.Null()),
					expectHeartbeat("tags", knownvalue.SetSizeExact(0)),
					expectHeartbeat("escalation_policy_id", knownvalue.Null()),
					expectHeartbeat("paused", knownvalue.Bool(false)),
					expectHeartbeat("ping_url", knownvalue.StringRegexp(regexp.MustCompile(`/v1/uptime/heartbeats/[0-9a-f]{24}/ping$`))),
					expectHeartbeat("created_at", knownvalue.NotNull()),
					statecheck.ExpectSensitiveValue(heartbeatAddr, tfjsonpath.New("ping_url")),
				},
				Check: captureID(heartbeatAddr, &id),
			},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateVerify: true},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{
				// Renaming keeps the computed values known in the plan: the
				// interval only changes with the cron expression.
				Config: heartbeatConfig(name+"-renamed", "*/15 * * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("interval_seconds"), knownvalue.Int64Exact(900)),
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("ping_url"), knownvalue.NotNull()),
				}},
				Check: expectScheduleSets(env, &id, 1),
			},
			{
				Config: full,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue(heartbeatAddr, tfjsonpath.New("interval_seconds")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(heartbeatAddr, tfjsonpath.New("id")),
					samePingURL.AddStateValue(heartbeatAddr, tfjsonpath.New("ping_url")),
					expectHeartbeat("cron", knownvalue.StringExact("0 2 * * *")),
					expectHeartbeat("interval_seconds", knownvalue.Int64Exact(86400)),
					expectHeartbeat("grace_seconds", knownvalue.Int64Exact(600)),
					expectHeartbeat("team", knownvalue.StringExact("billing")),
					expectHeartbeat("region", knownvalue.StringExact("global")),
					expectHeartbeat("tags", setOf("billing", "nightly")),
					expectHeartbeat("paused", knownvalue.Bool(true)),
				},
				Check: expectScheduleSets(env, &id, 2),
			},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateVerify: true},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{
				// Removing plain optional attributes clears them; attributes with
				// a server default (grace_seconds, paused) keep their value.
				Config: heartbeatConfig(name+"-renamed", "0 2 * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("team", knownvalue.Null()),
					expectHeartbeat("region", knownvalue.Null()),
					expectHeartbeat("tags", knownvalue.SetSizeExact(0)),
					expectHeartbeat("grace_seconds", knownvalue.Int64Exact(600)),
					expectHeartbeat("paused", knownvalue.Bool(true)),
				},
				Check: expectScheduleSets(env, &id, 2),
			},
			{
				PreConfig: func() {
					h, err := uptime.GetHeartbeat(context.Background(), env.Client, id)
					if err != nil {
						t.Fatalf("reading heartbeat: %v", err)
					}
					if h.Team != nil || h.Region != nil || len(h.Tags) != 0 || !h.IsPaused() {
						t.Fatalf("heartbeat on the platform = %+v", h)
					}
				},
				Config: heartbeatConfig(name+"-renamed", "0 2 * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			{
				Config: heartbeatConfig(name+"-renamed", "0 2 * * *", `paused = false`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("paused", knownvalue.Bool(false)),
				},
				Check: expectScheduleSets(env, &id, 2),
			},
		},
	})
}

func TestHeartbeatResource_cronForms(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				// 6 fields: leading seconds.
				Config: heartbeatConfig(name, "0 */2 * * * *"),
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("cron", knownvalue.StringExact("0 */2 * * * *")),
				},
			},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateVerify: true},
			{
				Config: heartbeatConfig(name, "@daily", `grace_seconds = 0`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("cron", knownvalue.StringExact("@daily")),
					expectHeartbeat("interval_seconds", knownvalue.Int64Exact(86400)),
					expectHeartbeat("grace_seconds", knownvalue.Int64Exact(0)),
				},
			},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestHeartbeatResource_references(t *testing.T) {
	env := newEnv(t)
	refs := seedRefs(t, env)
	name := acctest.RandomName("hb")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: heartbeatConfig(name, "@hourly", `escalation_policy_id = "`+policyA+`"`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("escalation_policy_id", knownvalue.StringExact(policyA)),
				},
			},
			{ResourceName: heartbeatAddr, ImportState: true, ImportStateVerify: true},
			{
				Config: heartbeatConfig(name, "@hourly", `escalation_policy_id = "`+policyB+`"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("escalation_policy_id", knownvalue.StringExact(policyB)),
				},
			},
			{
				PreConfig:          func() { refs.deletePolicy(policyB) },
				Config:             heartbeatConfig(name, "@hourly", `escalation_policy_id = "`+policyB+`"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config:      heartbeatConfig(name, "@hourly", `escalation_policy_id = "`+policyB+`"`),
				ExpectError: expectError(`unknown escalation policy ` + policyB),
			},
			{
				Config: heartbeatConfig(name, "@hourly", `escalation_policy_id = "`+policyA+`"`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("escalation_policy_id", knownvalue.StringExact(policyA)),
				},
			},
			{
				Config: heartbeatConfig(name, "@hourly"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("escalation_policy_id"), knownvalue.Null()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectHeartbeat("escalation_policy_id", knownvalue.Null()),
				},
			},
		},
	})
}

func TestHeartbeatResource_outOfBandChanges(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")
	var id string
	cfg := heartbeatConfig(name, "*/5 * * * *", `team = "data"`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: cfg, Check: captureID(heartbeatAddr, &id)},
			{
				PreConfig: mustDo(t, "editing the heartbeat out of band", func(ctx context.Context) error {
					_, err := uptime.UpdateHeartbeat(ctx, env.Client, id, uptime.HeartbeatRequest{
						Team:   client.Value("growth"),
						Grace:  client.Value(int64(900)),
						Paused: client.Value(true),
					})
					return err
				}),
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("team"), knownvalue.StringExact("data")),
					plancheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("grace_seconds"), knownvalue.Int64Exact(900)),
					// Left to the web UI: not predicted by an update, kept by the apply.
					plancheck.ExpectUnknownValue(heartbeatAddr, tfjsonpath.New("paused")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("paused"), knownvalue.Bool(true)),
				},
			},
			{
				PreConfig: mustDo(t, "deleting the heartbeat out of band", func(ctx context.Context) error {
					return uptime.DeleteHeartbeat(ctx, env.Client, id)
				}),
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

func TestHeartbeatResource_validation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")

	planErrors := []struct {
		config string
		err    string
	}{
		{heartbeatConfig(name, "every day"), `Invalid cron expression`},
		{heartbeatConfig(name, "* * * *"), `Invalid cron expression`},
		{heartbeatConfig(name, "* * * * * * *"), `Invalid cron expression`},
		{heartbeatConfig(name, "@reboot"), `Invalid cron expression`},
		{heartbeatConfig(name, " 0 2 * * *"), `Invalid cron expression`},
		{heartbeatConfig(name, "@daily", `grace_seconds = 86401`), `value must be between 0 and 86400, got: 86401`},
		{heartbeatConfig(name, "@daily", `team = ""`), `string length must be at least 1`},
		{heartbeatConfig(name, "@daily", `escalation_policy_id = "nope"`), `must be a lowercase UUID`},
		{heartbeatConfig(name+" ", "@daily"), `must not start or end with whitespace`},
	}
	steps := make([]resource.TestStep, 0, len(planErrors)+2)
	for _, c := range planErrors {
		steps = append(steps, resource.TestStep{Config: c.config, PlanOnly: true, ExpectError: expectError(c.err)})
	}
	steps = append(steps,
		// Well-formed but out of range: rejected by the platform's cron parser.
		resource.TestStep{Config: heartbeatConfig(name, "61 * * * *"), ExpectError: expectError(`Unable to create heartbeat`)},
		resource.TestStep{
			Config:      heartbeatConfig(name, "@daily", `escalation_policy_id = "`+unknownUUID+`"`),
			ExpectError: expectError(`unknown escalation policy ` + unknownUUID),
		},
	)
	env.Test(resource.TestCase{CheckDestroy: checkDestroyed(env), Steps: steps})
}
