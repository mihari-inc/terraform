package uptime_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const (
	examplesDir        = "../../../examples/"
	monitorExample     = examplesDir + "resources/mihari_monitor/resource.tf"
	heartbeatExample   = examplesDir + "resources/mihari_heartbeat/resource.tf"
	monitorDSExample   = examplesDir + "data-sources/mihari_monitor/data-source.tf"
	monitorsDSExample  = examplesDir + "data-sources/mihari_monitors/data-source.tf"
	heartbeatDSExample = examplesDir + "data-sources/mihari_heartbeat/data-source.tf"

	exampleMonitorID   = `"3d8f2a61-5c0e-4b7a-9f13-6e2b1c4d5a70"`
	exampleHeartbeatID = `"8a4e6c12-0b3f-4d59-a7e1-2c9f5b3d6e84"`
)

func readExample(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	return string(raw)
}

// The registry examples must apply cleanly: they are documentation users
// copy. Only the escalation policy (another domain) and the example IDs and
// names are swapped for objects of the fake organization.
func TestExamples(t *testing.T) {
	env := newEnv(t)
	seedRefs(t, env) // skips in real mode: the examples use fixed names and IDs

	policy := strings.NewReplacer("mihari_escalation_policy.payments.id", `"`+policyA+`"`)
	resources := policy.Replace(readExample(t, monitorExample) + "\n" + readExample(t, heartbeatExample))
	lookups := strings.NewReplacer(
		`"Website"`, `"Payments API"`,
		exampleMonitorID, "mihari_monitor.payments_api.id",
		exampleHeartbeatID, "mihari_heartbeat.queue_sweeper.id",
	).Replace(readExample(t, monitorDSExample) + "\n" + readExample(t, monitorsDSExample) + "\n" +
		readExample(t, heartbeatDSExample))
	vars := config.Variables{"health_check_token": config.StringVariable("example-token")}
	monitor := func(name string) string { return "mihari_monitor." + name }

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:          resources,
				ConfigVariables: vars,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(monitor("payments_api"), tfjsonpath.New("escalation_policy_id"), knownvalue.StringExact(policyA)),
					statecheck.ExpectKnownValue(monitor("payments_api"), tfjsonpath.New("request_headers").AtSliceIndex(1).AtMapKey("value"),
						knownvalue.StringExact("Bearer example-token")),
					statecheck.ExpectKnownValue(monitor("webhook_receiver"), tfjsonpath.New("request_body"), knownvalue.StringExact(`{"ping":true}`)),
					statecheck.ExpectKnownValue(monitor("postgres"), tfjsonpath.New("interval_seconds"), knownvalue.Int64Exact(30)),
					statecheck.ExpectKnownValue(monitor("certificate"), tfjsonpath.New("ssl_expiry_threshold_days"), knownvalue.Int64Exact(30)),
					statecheck.ExpectKnownValue(monitor("spf"), tfjsonpath.New("dns_record_type"), knownvalue.StringExact("TXT")),
					statecheck.ExpectKnownValue(monitor("legacy_api"), tfjsonpath.New("status"), knownvalue.StringExact("paused")),
					statecheck.ExpectKnownValue("mihari_heartbeat.nightly_billing", tfjsonpath.New("interval_seconds"), knownvalue.Int64Exact(86400)),
					statecheck.ExpectKnownValue("mihari_heartbeat.queue_sweeper", tfjsonpath.New("grace_seconds"), knownvalue.Int64Exact(120)),
					statecheck.ExpectKnownOutputValue("nightly_billing_ping_url", knownvalue.NotNull()),
				},
			},
			{
				Config:          resources + "\n" + lookups,
				ConfigVariables: vars,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(monitor("payments_api"), tfjsonpath.New("id"),
						"data.mihari_monitor.website", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownOutputValue("payments_monitors_down", knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownValue("data.mihari_monitors.apis", tfjsonpath.New("monitors"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("Legacy API")}),
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("Payments API")}),
					})),
					statecheck.CompareValuePairs(monitor("legacy_api"), tfjsonpath.New("id"),
						"data.mihari_monitors.paused", tfjsonpath.New("monitors").AtSliceIndex(0).AtMapKey("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs("mihari_heartbeat.nightly_billing", tfjsonpath.New("ping_url"),
						"data.mihari_heartbeat.nightly_billing", tfjsonpath.New("ping_url"), compare.ValuesSame()),
					statecheck.ExpectKnownValue("data.mihari_heartbeat.nightly_billing", tfjsonpath.New("last_ping_at"), knownvalue.Null()),
				},
			},
		},
	})
}

// The data source examples as published: schema-valid, the lookups only fail
// because the example objects do not exist in an empty organization.
func TestExamples_publishedDataSources(t *testing.T) {
	env := newEnv(t)
	seedRefs(t, env)

	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{Config: readExample(t, monitorDSExample), ExpectError: expectError(`Monitor not found`)},
			{Config: readExample(t, heartbeatDSExample), ExpectError: expectError(`Heartbeat not found`)},
			{
				Config: readExample(t, monitorsDSExample),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownOutputValue("paused_monitor_ids", knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownOutputValue("payments_monitors_down", knownvalue.ListSizeExact(0)),
				},
			},
		},
	})
}
