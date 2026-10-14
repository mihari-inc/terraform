package uptime_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
)

const monitorAddr = "mihari_monitor.test"

func monitorMinimal(name string) string {
	return fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name   = %q
  type   = "http"
  target = "https://example.com/health"
}
`, name)
}

func monitorFull(name string) string {
	return fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name                 = %q
  type                 = "http"
  target               = "https://example.com/api"
  method               = "POST"
  expected_status_code = 201
  keyword              = "ok"
  request_body         = jsonencode({ ping = true })
  request_headers = [
    { name = "Authorization", value = "Bearer s3cret" },
    { name = "Accept", value = "application/json" },
  ]
  follow_redirects      = false
  interval_seconds      = 120
  timeout_ms            = 5000
  retries               = 1
  degraded_threshold_ms = 2000
  regions               = ["EU-WEST-1"]
  team                  = "platform"
  tags                  = ["api", "critical"]
  github_repo           = "mihari-inc/platform"
}
`, name)
}

func monitorWithPaused(name string, paused bool) string {
	return fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name   = %q
  type   = "http"
  target = "https://example.com/health"
  paused = %t
}
`, name, paused)
}

func expectMonitor(attr string, check knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(monitorAddr, tfjsonpath.New(attr), check)
}

func TestMonitorResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				// Create with server defaults only.
				Config: monitorMinimal(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionCreate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("id", knownvalue.NotNull()),
					expectMonitor("name", knownvalue.StringExact(name)),
					expectMonitor("method", knownvalue.Null()),
					expectMonitor("expected_status_code", knownvalue.Int64Exact(200)),
					expectMonitor("keyword", knownvalue.Null()),
					expectMonitor("request_body", knownvalue.Null()),
					expectMonitor("request_headers", knownvalue.Null()),
					expectMonitor("follow_redirects", knownvalue.Bool(true)),
					expectMonitor("dns_record_type", knownvalue.Null()),
					expectMonitor("dns_expected_value", knownvalue.Null()),
					expectMonitor("interval_seconds", knownvalue.Int64Exact(60)),
					expectMonitor("timeout_ms", knownvalue.Int64Exact(10000)),
					expectMonitor("retries", knownvalue.Int64Exact(2)),
					expectMonitor("degraded_threshold_ms", knownvalue.Int64Exact(1000)),
					expectMonitor("verify_ssl", knownvalue.Bool(true)),
					expectMonitor("ssl_expiry_threshold_days", knownvalue.Null()),
					expectMonitor("regions", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("EU-WEST-1")})),
					expectMonitor("team", knownvalue.Null()),
					expectMonitor("tags", knownvalue.SetSizeExact(0)),
					expectMonitor("escalation_policy_id", knownvalue.Null()),
					expectMonitor("github_repo", knownvalue.Null()),
					expectMonitor("data_source_ids", knownvalue.SetSizeExact(0)),
					expectMonitor("paused", knownvalue.Bool(false)),
					expectMonitor("status", knownvalue.NotNull()),
					expectMonitor("created_at", knownvalue.NotNull()),
				},
				Check: captureID(monitorAddr, &id),
			},
			{
				ResourceName:      monitorAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// An import block for the existing object plans no change.
				ResourceName:    monitorAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// Every attribute set, in place.
				Config: monitorFull(name + "-renamed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectSensitiveValue(monitorAddr, tfjsonpath.New("request_headers").AtSliceIndex(0).AtMapKey("value")),
					plancheck.ExpectSensitiveValue(monitorAddr, tfjsonpath.New("request_body")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("name", knownvalue.StringExact(name+"-renamed")),
					expectMonitor("method", knownvalue.StringExact("POST")),
					expectMonitor("expected_status_code", knownvalue.Int64Exact(201)),
					expectMonitor("keyword", knownvalue.StringExact("ok")),
					expectMonitor("request_body", knownvalue.StringExact(`{"ping":true}`)),
					expectMonitor("request_headers", knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"name": knownvalue.StringExact("Authorization"), "value": knownvalue.StringExact("Bearer s3cret"),
						}),
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"name": knownvalue.StringExact("Accept"), "value": knownvalue.StringExact("application/json"),
						}),
					})),
					expectMonitor("follow_redirects", knownvalue.Bool(false)),
					expectMonitor("interval_seconds", knownvalue.Int64Exact(120)),
					expectMonitor("timeout_ms", knownvalue.Int64Exact(5000)),
					expectMonitor("retries", knownvalue.Int64Exact(1)),
					expectMonitor("degraded_threshold_ms", knownvalue.Int64Exact(2000)),
					expectMonitor("team", knownvalue.StringExact("platform")),
					expectMonitor("tags", knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("api"), knownvalue.StringExact("critical"),
					})),
					expectMonitor("github_repo", knownvalue.StringExact("mihari-inc/platform")),
				},
			},
			{
				ResourceName:      monitorAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:    monitorAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// Removing plain optional attributes clears them server-side;
				// attributes with a server default keep their current value.
				Config: monitorMinimal(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("method", knownvalue.Null()),
					expectMonitor("keyword", knownvalue.Null()),
					expectMonitor("request_body", knownvalue.Null()),
					expectMonitor("request_headers", knownvalue.Null()),
					expectMonitor("team", knownvalue.Null()),
					expectMonitor("github_repo", knownvalue.Null()),
					expectMonitor("tags", knownvalue.SetSizeExact(0)),
					expectMonitor("interval_seconds", knownvalue.Int64Exact(120)),
					expectMonitor("follow_redirects", knownvalue.Bool(false)),
				},
			},
			{
				PreConfig: func() {
					m, err := uptime.GetMonitor(context.Background(), env.Client, id)
					if err != nil {
						t.Fatalf("reading monitor: %v", err)
					}
					if m.Method != nil || m.Config.Keyword != nil || m.Config.RequestBody != nil || m.Team != nil ||
						m.Config.GithubRepo != nil || len(m.Config.RequestHeaders) != 0 || len(m.Tags) != 0 {
						t.Fatalf("optional fields were not cleared on the platform: %+v %+v", m, m.Config)
					}
				},
				Config: monitorMinimal(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			{
				Config: monitorWithPaused(name, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(monitorAddr, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("paused", knownvalue.Bool(true)),
					expectMonitor("status", knownvalue.StringExact("paused")),
				},
			},
			{
				Config: monitorWithPaused(name, false),
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("paused", knownvalue.Bool(false)),
					expectMonitor("status", knownvalue.StringRegexp(regexp.MustCompile(`^(up|degraded|recovering|down)$`))),
				},
			},
			{
				// Dropping `paused` from the configuration keeps the current value.
				Config: monitorMinimal(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}
