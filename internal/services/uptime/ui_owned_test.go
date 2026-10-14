package uptime_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
)

// `paused` and `data_source_ids` are left to the web UI when unset: an
// operator may pause the check, or a linked source may go away, between a
// saved plan and its apply. The apply must accept what the API answers.

func TestMonitorResource_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	refs := seedRefs(t, env)
	name := acctest.RandomName("mon")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: monitorWith(name, `data_source_ids = `+hclSet(sourceA, sourceB)),
				Check:  captureID(monitorAddr, &id),
			},
			{
				// Unset: the links are kept, without a diff.
				Config: monitorWith(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			{
				Config: monitorWith(name + "-v2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("pausing the monitor and deleting a source", func(ctx context.Context) error {
						env.Fake.Do(func() { delete(refs.sources, sourceA) })
						_, err := uptime.UpdateMonitor(ctx, env.Client, id, uptime.MonitorRequest{Paused: client.Value(true)})
						return err
					}),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("name", knownvalue.StringExact(name+"-v2")),
					expectMonitor("paused", knownvalue.Bool(true)),
					expectMonitor("data_source_ids", setOf(sourceB)),
				},
			},
			{
				Config: monitorWith(name + "-v2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

func TestHeartbeatResource_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: heartbeatConfig(name, "0 3 * * *"),
				Check:  captureID(heartbeatAddr, &id),
			},
			{
				Config: heartbeatConfig(name+"-v2", "0 3 * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(heartbeatAddr, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("pausing the heartbeat", func(ctx context.Context) error {
						_, err := uptime.UpdateHeartbeat(ctx, env.Client, id, uptime.HeartbeatRequest{Paused: client.Value(true)})
						return err
					}),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-v2")),
					statecheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("paused"), knownvalue.Bool(true)),
				},
			},
			{
				Config: heartbeatConfig(name+"-v2", "0 3 * * *"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}
