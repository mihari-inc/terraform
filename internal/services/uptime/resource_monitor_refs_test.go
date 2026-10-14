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
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
)

// monitorWith renders an http monitor with extra attribute lines.
func monitorWith(name string, lines ...string) string {
	return fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name   = %q
  type   = "http"
  target = "https://example.com/health"
  %s
}
`, name, strings.Join(lines, "\n  "))
}

func hclSet(values ...string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func setOf(values ...string) knownvalue.Check {
	checks := make([]knownvalue.Check, len(values))
	for i, v := range values {
		checks[i] = knownvalue.StringExact(v)
	}
	return knownvalue.SetExact(checks)
}

func TestMonitorResource_references(t *testing.T) {
	env := newEnv(t)
	refs := seedRefs(t, env)
	name := acctest.RandomName("mon")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: monitorWith(name,
					`escalation_policy_id = "`+policyA+`"`,
					`data_source_ids      = `+hclSet(sourceA)),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("escalation_policy_id", knownvalue.StringExact(policyA)),
					expectMonitor("data_source_ids", setOf(sourceA)),
				},
			},
			{ResourceName: monitorAddr, ImportState: true, ImportStateVerify: true},
			{
				// Both references change in place.
				Config: monitorWith(name,
					`escalation_policy_id = "`+policyB+`"`,
					`data_source_ids      = `+hclSet(sourceB, sourceA)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("escalation_policy_id", knownvalue.StringExact(policyB)),
					expectMonitor("data_source_ids", setOf(sourceA, sourceB)),
				},
			},
			{
				// data_source_ids is Optional+Computed: once unset, the links
				// (possibly made in the web UI) are kept, without a diff.
				Config: monitorWith(name, `escalation_policy_id = "`+policyB+`"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("data_source_ids", setOf(sourceA, sourceB)),
				},
			},
			{
				// Deleting the policy on the platform nulls the reference (ON
				// DELETE SET NULL): the next plan wants it back.
				PreConfig:          func() { refs.deletePolicy(policyB) },
				Config:             monitorWith(name, `escalation_policy_id = "`+policyB+`"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				// ...and re-applying a deleted policy is a clear API error.
				Config:      monitorWith(name, `escalation_policy_id = "`+policyB+`"`),
				ExpectError: regexp.MustCompile(`unknown escalation policy\s+` + policyB),
			},
			{
				Config: monitorWith(name, `escalation_policy_id = "`+policyA+`"`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("escalation_policy_id", knownvalue.StringExact(policyA)),
				},
			},
			{
				// A deleted data source disappears from the links: no diff
				// while data_source_ids is unset.
				PreConfig: func() { env.Fake.Do(func() { delete(refs.sources, sourceA) }) },
				Config:    monitorWith(name, `escalation_policy_id = "`+policyA+`"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("data_source_ids", setOf(sourceB)),
				},
			},
			{
				// Clearing: removing the policy sends null, `[]` drops the links.
				Config: monitorWith(name, `data_source_ids = []`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(monitorAddr, tfjsonpath.New("escalation_policy_id"), knownvalue.Null()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("escalation_policy_id", knownvalue.Null()),
					expectMonitor("data_source_ids", knownvalue.SetSizeExact(0)),
				},
			},
			{ResourceName: monitorAddr, ImportState: true, ImportStateVerify: true},
			{
				Config:      monitorWith(name, `data_source_ids = `+hclSet(sourceA)),
				ExpectError: regexp.MustCompile(`unknown data source\s+` + sourceA),
			},
		},
	})
}

func TestMonitorResource_typesUpdateInPlace(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	tcp := fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name   = %q
  type   = "tcp"
  target = "db.example.com:5432"
}
`, name)
	dns := fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name               = %q
  type               = "dns"
  target             = "example.com"
  dns_record_type    = "TXT"
  dns_expected_value = "v=spf1"
}
`, name)
	ssl := fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name                      = %q
  type                      = "ssl"
  target                    = "example.com:443"
  verify_ssl                = false
  ssl_expiry_threshold_days = 30
}
`, name)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: tcp,
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("type", knownvalue.StringExact("tcp")),
					expectMonitor("target", knownvalue.StringExact("db.example.com:5432")),
					expectMonitor("method", knownvalue.Null()),
				},
			},
			{
				Config: dns,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("type", knownvalue.StringExact("dns")),
					expectMonitor("dns_record_type", knownvalue.StringExact("TXT")),
					expectMonitor("dns_expected_value", knownvalue.StringExact("v=spf1")),
				},
			},
			{ResourceName: monitorAddr, ImportState: true, ImportStateVerify: true},
			{
				Config: ssl,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(monitorAddr, tfjsonpath.New("id")),
					expectMonitor("type", knownvalue.StringExact("ssl")),
					expectMonitor("verify_ssl", knownvalue.Bool(false)),
					expectMonitor("ssl_expiry_threshold_days", knownvalue.Int64Exact(30)),
					// The DNS settings were cleared when they left the configuration.
					expectMonitor("dns_record_type", knownvalue.Null()),
					expectMonitor("dns_expected_value", knownvalue.Null()),
				},
			},
			{ResourceName: monitorAddr, ImportState: true, ImportStateVerify: true},
			{ResourceName: monitorAddr, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
		},
	})
}

func TestMonitorResource_createPaused(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: monitorWith(name, `paused = true`, `interval_seconds = 300`, `regions = ["EU-WEST-1"]`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("paused", knownvalue.Bool(true)),
					expectMonitor("status", knownvalue.StringExact("paused")),
					expectMonitor("interval_seconds", knownvalue.Int64Exact(300)),
				},
			},
			{ResourceName: monitorAddr, ImportState: true, ImportStateVerify: true},
			{
				// Unset: the monitor stays paused, without a diff.
				Config: monitorWith(name, `interval_seconds = 300`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			{
				Config: monitorWith(name, `paused = false`, `interval_seconds = 300`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue(monitorAddr, tfjsonpath.New("status")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("paused", knownvalue.Bool(false)),
				},
			},
		},
	})
}

// Changes made in the web UI: Optional+Computed attributes the configuration
// does not set keep the platform's value; configured ones are restored.
func TestMonitorResource_outOfBandChanges(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")
	var id string
	cfg := monitorWith(name, `team = "payments"`, `timeout_ms = 5000`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  captureID(monitorAddr, &id),
			},
			{
				PreConfig: mustDo(t, "editing the monitor out of band", func(ctx context.Context) error {
					_, err := uptime.UpdateMonitor(ctx, env.Client, id, uptime.MonitorRequest{
						Team:            client.Value("growth"),
						TimeoutMs:       client.Value(int64(20000)),
						IntervalSeconds: client.Value(int64(300)),
						Retries:         client.Value(int64(5)),
						Paused:          client.Value(true),
					})
					return err
				}),
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(monitorAddr, tfjsonpath.New("team"), knownvalue.StringExact("payments")),
					plancheck.ExpectKnownValue(monitorAddr, tfjsonpath.New("timeout_ms"), knownvalue.Int64Exact(5000)),
					plancheck.ExpectKnownValue(monitorAddr, tfjsonpath.New("interval_seconds"), knownvalue.Int64Exact(300)),
					plancheck.ExpectKnownValue(monitorAddr, tfjsonpath.New("retries"), knownvalue.Int64Exact(5)),
					// Left to the web UI: not predicted by an update, kept by the apply.
					plancheck.ExpectUnknownValue(monitorAddr, tfjsonpath.New("paused")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("team", knownvalue.StringExact("payments")),
					expectMonitor("timeout_ms", knownvalue.Int64Exact(5000)),
					expectMonitor("interval_seconds", knownvalue.Int64Exact(300)),
					expectMonitor("paused", knownvalue.Bool(true)),
				},
			},
			{
				// Deleted outside Terraform: removed from the state on refresh,
				// planned for creation again.
				PreConfig: mustDo(t, "deleting the monitor out of band", func(ctx context.Context) error {
					return uptime.DeleteMonitor(ctx, env.Client, id)
				}),
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}
