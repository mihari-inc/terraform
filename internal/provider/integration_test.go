package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation/escalationfake"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification/notificationfake"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/oncall"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/oncall/oncallfake"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage/statuspagefake"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry/telemetryfake"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime/uptimefake"
)

// wholeProvider is every domain at once, wired to every fake: references
// across domains (policy → schedule/channel, monitor → policy/source,
// component → monitor/heartbeat) are resolved by the other domains' fakes,
// the same way the platform resolves them.
func wholeProvider() acctest.Domain {
	var dataSources []func() datasource.DataSource
	// acctest adds the organization data sources itself.
	dataSources = append(dataSources, uptime.DataSources()...)
	dataSources = append(dataSources, escalation.DataSources()...)
	dataSources = append(dataSources, oncall.DataSources()...)
	dataSources = append(dataSources, notification.DataSources()...)
	dataSources = append(dataSources, statuspage.DataSources()...)
	dataSources = append(dataSources, telemetry.DataSources()...)
	return acctest.Domain{
		Resources:   Resources(),
		DataSources: dataSources,
		Fakes: []func(*acctest.FakeAPI){
			uptimefake.Register,
			escalationfake.Register,
			oncallfake.Register,
			notificationfake.Register,
			statuspagefake.Register,
			telemetryfake.Register,
		},
	}
}

// completeConfig is examples/complete/main.tf adapted to the test
// environment: real member emails, a unique status page slug, no variable.
func completeConfig(t *testing.T, env *acctest.Env, slug string) string {
	t.Helper()
	raw, err := os.ReadFile("../../examples/complete/main.tf")
	if err != nil {
		t.Fatalf("reading the complete example: %v", err)
	}
	cfg := string(raw)

	// The terraform block pins the registry source; tests use the in-process
	// provider factories instead.
	if i := strings.Index(cfg, "# Token from MIHARI_API_TOKEN."); i > 0 {
		cfg = cfg[i:]
	}
	second := env.SecondUserEmail()
	if second == "" {
		// A one-person rotation when the real test organization has one member.
		cfg = strings.ReplaceAll(cfg, ", data.mihari_member.bob.user_id]", "]")
		cfg = strings.Replace(cfg, "data \"mihari_member\" \"bob\" {\n  email = \"bob@example.com\"\n}\n", "", 1)
	}
	replacements := map[string]string{
		`provider "mihari" {}`: ``,
		`"alice@example.com"`:  fmt.Sprintf("%q", env.UserEmail()),
		`"example-status"`:     fmt.Sprintf("%q", slug),
		`"Payments · primary"`: fmt.Sprintf("%q", slug+" primary"),
		`"Payments"`:           fmt.Sprintf("%q", slug+" policy"),
		`"ops-slack"`:          fmt.Sprintf("%q", slug+" slack"),
		// A separate block: gofmt 1.26 and 1.27 align one mixing short and
		// long keys differently, and CI runs both (test job, golangci-lint).

		`slack_webhook_url = var.slack_webhook_url`: `slack_webhook_url = "https://hooks.slack.com/services/T0000000/B0000000/tfacc0000000000000000000"`,
		`"https://api.example.com/health"`:          `"https://example.com/"`,
	}
	if second != "" {
		replacements[`"bob@example.com"`] = fmt.Sprintf("%q", second)
	}
	for old, repl := range replacements {
		if !strings.Contains(cfg, old) {
			t.Fatalf("examples/complete/main.tf no longer contains %q: update this test", old)
		}
		cfg = strings.ReplaceAll(cfg, old, repl)
	}
	// The variable block is now unused; drop it.
	if i := strings.Index(cfg, "variable \"slack_webhook_url\""); i >= 0 {
		end := strings.Index(cfg[i:], "}\n")
		cfg = cfg[:i] + cfg[i+end+2:]
	}
	return cfg
}

func TestIntegration_completeExample(t *testing.T) {
	env := acctest.New(t, wholeProvider())
	slug := acctest.RandomName("e2e")

	var scheduleID string
	env.Test(resource.TestCase{
		CheckDestroy: checkAllDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: completeConfig(t, env, slug),
				ConfigStateChecks: []statecheck.StateCheck{
					// Cross-domain references land where they should.
					statecheck.CompareValuePairs(
						"mihari_monitor.api", tfjsonpath.New("escalation_policy_id"),
						"mihari_escalation_policy.payments", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(
						"mihari_heartbeat.nightly_billing", tfjsonpath.New("escalation_policy_id"),
						"mihari_escalation_policy.payments", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(
						"mihari_escalation_policy.payments", tfjsonpath.New("steps").AtSliceIndex(0).AtMapKey("targets").AtSliceIndex(0).AtMapKey("id"),
						"mihari_on_call_schedule.primary", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(
						"mihari_status_page_component.api", tfjsonpath.New("monitor_id"),
						"mihari_monitor.api", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(
						"mihari_status_page_component.api", tfjsonpath.New("section_id"),
						"mihari_status_page_section.core", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue("mihari_escalation_policy.payments",
						tfjsonpath.New("steps").AtSliceIndex(0).AtMapKey("channel_ids"), knownvalue.SetSizeExact(1)),
					statecheck.ExpectKnownValue("mihari_escalation_policy.payments",
						tfjsonpath.New("steps").AtSliceIndex(0).AtMapKey("targets").AtSliceIndex(0).AtMapKey("label"),
						knownvalue.StringExact(slug+" primary")),
					statecheck.ExpectSensitiveValue("mihari_heartbeat.nightly_billing", tfjsonpath.New("ping_url")),
				},
				Check: func(s *terraform.State) error {
					scheduleID = s.RootModule().Resources["mihari_on_call_schedule.primary"].Primary.ID
					return nil
				},
			},
			{
				// A schedule an escalation step still targets cannot be deleted
				// out of band: the platform answers 409 and keeps it.
				PreConfig: func() {
					err := env.Client.Delete(context.Background(), client.Path("v1", "on-call", "schedules", scheduleID))
					if !client.IsConflict(err) {
						t.Fatalf("deleting a targeted schedule: want 409, got %v", err)
					}
				},
				Config:   completeConfig(t, env, slug),
				PlanOnly: true,
			},
		},
	})
}

// checkAllDestroyed asserts that every object of the configuration is gone,
// which also proves Terraform destroyed them in an order the API accepts
// (the policy before the schedule it targets).
func checkAllDestroyed(env *acctest.Env) resource.TestCheckFunc {
	paths := map[string]func(id string) string{
		"mihari_monitor":              func(id string) string { return client.Path("v1", "uptime", "monitors", id) },
		"mihari_heartbeat":            func(id string) string { return client.Path("v1", "uptime", "heartbeats", id) },
		"mihari_escalation_policy":    func(id string) string { return client.Path("v1", "escalation-policies", id) },
		"mihari_on_call_schedule":     func(id string) string { return client.Path("v1", "on-call", "schedules", id) },
		"mihari_notification_channel": func(id string) string { return client.Path("v1", "notification-channels", id) },
		"mihari_status_page":          func(id string) string { return client.Path("v1", "uptime", "status-pages", id) },
	}
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			path, ok := paths[rs.Type]
			if !ok {
				continue
			}
			err := env.Client.Get(context.Background(), path(rs.Primary.ID), nil, nil)
			if err == nil {
				return fmt.Errorf("%s %s still exists after destroy", rs.Type, rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}
