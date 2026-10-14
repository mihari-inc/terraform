package uptime_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

func sameAs(resourceAddr, dataAddr string, attrs ...string) []statecheck.StateCheck {
	checks := make([]statecheck.StateCheck, 0, len(attrs))
	for _, a := range attrs {
		checks = append(checks, statecheck.CompareValuePairs(
			resourceAddr, tfjsonpath.New(a), dataAddr, tfjsonpath.New(a), compare.ValuesSame()))
	}
	return checks
}

var monitorAttrs = []string{
	"id", "name", "type", "target", "method", "expected_status_code", "keyword", "request_body", "request_headers",
	"follow_redirects", "dns_record_type", "dns_expected_value", "interval_seconds", "timeout_ms", "retries",
	"degraded_threshold_ms", "verify_ssl", "ssl_expiry_threshold_days", "regions", "team", "tags",
	"escalation_policy_id", "github_repo", "data_source_ids", "paused", "created_at",
}

func TestMonitorDataSource(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")
	resources := monitorFull(name) + fmt.Sprintf(`
resource "mihari_monitor" "twin_a" {
  name   = "%[1]s-twin"
  type   = "tcp"
  target = "db.example.com:5432"
}

resource "mihari_monitor" "twin_b" {
  name   = "%[1]s-twin"
  type   = "ping"
  target = "db.example.com"
}
`, name)
	lookups := `
data "mihari_monitor" "by_id" {
  id = mihari_monitor.test.id
}

data "mihari_monitor" "by_name" {
  name = mihari_monitor.test.name
}
`
	checks := append(sameAs(monitorAddr, "data.mihari_monitor.by_id", monitorAttrs...),
		sameAs(monitorAddr, "data.mihari_monitor.by_name", monitorAttrs...)...)
	checks = append(checks,
		statecheck.ExpectKnownValue("data.mihari_monitor.by_id", tfjsonpath.New("status"), knownvalue.NotNull()),
		statecheck.ExpectSensitiveValue("data.mihari_monitor.by_id", tfjsonpath.New("request_body")),
		statecheck.ExpectSensitiveValue("data.mihari_monitor.by_id",
			tfjsonpath.New("request_headers").AtSliceIndex(0).AtMapKey("value")),
	)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: resources},
			{Config: resources + lookups, ConfigStateChecks: checks},
			{
				// A monitor without headers exposes an empty list, not null.
				Config: resources + `
data "mihari_monitor" "twin" {
  id = mihari_monitor.twin_a.id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.mihari_monitor.twin", tfjsonpath.New("request_headers"), knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownValue("data.mihari_monitor.twin", tfjsonpath.New("method"), knownvalue.Null()),
				},
			},
			{
				Config:      resources + `data "mihari_monitor" "dup" { name = "` + name + `-twin" }`,
				ExpectError: expectError(`Several monitors match`),
			},
			{
				Config:      resources + `data "mihari_monitor" "none" { name = "` + name + `-missing" }`,
				ExpectError: expectError(`Monitor not found`),
			},
			{
				Config:      resources + `data "mihari_monitor" "gone" { id = "` + unknownUUID + `" }`,
				ExpectError: expectError(`Monitor not found`),
			},
			{
				Config:      resources + `data "mihari_monitor" "both" {` + "\n" + `  id   = "` + unknownUUID + `"` + "\n" + `  name = "x"` + "\n}",
				ExpectError: expectError(`Invalid Attribute Combination`),
			},
			{
				Config:      resources + `data "mihari_monitor" "neither" {}`,
				ExpectError: expectError(`Exactly one of these attributes must be configured: [id,name]`),
			},
			// The post-test destroy runs with the last configuration.
			{Config: resources},
		},
	})
}

func TestMonitorsDataSource(t *testing.T) {
	env := newEnv(t)
	prefix := acctest.RandomName("mons")
	resources := fmt.Sprintf(`
resource "mihari_monitor" "api" {
  name   = "%[1]s-api"
  type   = "http"
  target = "https://example.com/api"
  tags   = ["payments", "critical"]
}

resource "mihari_monitor" "db" {
  name   = "%[1]s-db"
  type   = "tcp"
  target = "db.example.com:5432"
  tags   = ["payments"]
  paused = true
}

resource "mihari_monitor" "cdn" {
  name   = "%[1]s-CDN"
  type   = "http"
  target = "https://cdn.example.com"
}
`, prefix)
	data := fmt.Sprintf(`
data "mihari_monitors" "all" {
  name = %[1]q
}

data "mihari_monitors" "http" {
  name = %[1]q
  type = "http"
}

data "mihari_monitors" "payments" {
  name = %[1]q
  tag  = "payments"
}

data "mihari_monitors" "paused" {
  name   = %[1]q
  paused = true
}

data "mihari_monitors" "case_insensitive" {
  name = "%[2]s-cdn"
}
`, prefix, prefix)
	names := func(values ...string) knownvalue.Check {
		checks := make([]knownvalue.Check, len(values))
		for i, v := range values {
			checks[i] = knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact(prefix + "-" + v)})
		}
		return knownvalue.ListExact(checks)
	}
	ds := func(name string) string { return "data.mihari_monitors." + name }

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: resources},
			{
				Config: resources + data,
				ConfigStateChecks: []statecheck.StateCheck{
					// Ordered by name (then ID).
					statecheck.ExpectKnownValue(ds("all"), tfjsonpath.New("monitors"), names("CDN", "api", "db")),
					statecheck.ExpectKnownValue(ds("http"), tfjsonpath.New("monitors"), names("CDN", "api")),
					statecheck.ExpectKnownValue(ds("payments"), tfjsonpath.New("monitors"), names("api", "db")),
					statecheck.ExpectKnownValue(ds("paused"), tfjsonpath.New("monitors"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"id":                   knownvalue.NotNull(),
							"name":                 knownvalue.StringExact(prefix + "-db"),
							"type":                 knownvalue.StringExact("tcp"),
							"target":               knownvalue.StringExact("db.example.com:5432"),
							"status":               knownvalue.StringExact("paused"),
							"paused":               knownvalue.Bool(true),
							"interval_seconds":     knownvalue.Int64Exact(60),
							"regions":              setOf("EU-WEST-1"),
							"tags":                 setOf("payments"),
							"escalation_policy_id": knownvalue.Null(),
						}),
					})),
					statecheck.ExpectKnownValue(ds("case_insensitive"), tfjsonpath.New("monitors"), names("CDN")),
					statecheck.CompareValuePairs(ds("paused"), tfjsonpath.New("monitors").AtSliceIndex(0).AtMapKey("id"),
						"mihari_monitor.db", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
			{
				Config: resources + `data "mihari_monitors" "none" { name = "` + prefix + `-nothing" }`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(ds("none"), tfjsonpath.New("monitors"), knownvalue.ListSizeExact(0)),
				},
			},
			{
				Config:      resources + `data "mihari_monitors" "bad" { type = "smtp" }`,
				ExpectError: expectError(`value must be one of`),
			},
			{Config: resources},
		},
	})
}

var heartbeatAttrs = []string{
	"id", "name", "cron", "grace_seconds", "team", "region", "tags", "escalation_policy_id", "paused", "ping_url",
	"interval_seconds", "created_at",
}

func TestHeartbeatDataSource(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hb")
	resources := heartbeatConfig(name, "0 3 * * *", `team = "ops"`, `region = "eu"`, `tags = ["etl"]`, `grace_seconds = 300`) +
		fmt.Sprintf(`
resource "mihari_heartbeat" "twin_a" {
  name = "%[1]s-twin"
  cron = "@hourly"
}

resource "mihari_heartbeat" "twin_b" {
  name = "%[1]s-twin"
  cron = "@daily"
}
`, name)
	lookups := `
data "mihari_heartbeat" "by_id" {
  id = mihari_heartbeat.test.id
}

data "mihari_heartbeat" "by_name" {
  name = mihari_heartbeat.test.name
}
`
	checks := append(sameAs(heartbeatAddr, "data.mihari_heartbeat.by_id", heartbeatAttrs...),
		sameAs(heartbeatAddr, "data.mihari_heartbeat.by_name", heartbeatAttrs...)...)
	checks = append(checks,
		statecheck.ExpectKnownValue("data.mihari_heartbeat.by_id", tfjsonpath.New("status"), knownvalue.StringExact("healthy")),
		statecheck.ExpectKnownValue("data.mihari_heartbeat.by_id", tfjsonpath.New("next_expected_at"), knownvalue.NotNull()),
		statecheck.ExpectSensitiveValue("data.mihari_heartbeat.by_id", tfjsonpath.New("ping_url")),
	)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: resources},
			{Config: resources + lookups, ConfigStateChecks: checks},
			{
				Config:      resources + `data "mihari_heartbeat" "dup" { name = "` + name + `-twin" }`,
				ExpectError: expectError(`Several heartbeats match`),
			},
			{
				Config:      resources + `data "mihari_heartbeat" "none" { name = "` + name + `-missing" }`,
				ExpectError: expectError(`Heartbeat not found`),
			},
			{
				Config:      resources + `data "mihari_heartbeat" "gone" { id = "` + unknownUUID + `" }`,
				ExpectError: expectError(`Heartbeat not found`),
			},
			{
				Config:      resources + `data "mihari_heartbeat" "neither" {}`,
				ExpectError: expectError(`Exactly one of these attributes must be configured: [id,name]`),
			},
			{Config: resources},
		},
	})
}
