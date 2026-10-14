package notification_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

func TestNotificationChannelDataSource(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("ds")
	url := webhookURL(name)
	config := fmt.Sprintf(`
resource "mihari_notification_channel" "test" {
  name    = %q
  type    = "webhook"
  url     = %q
  enabled = false
}

data "mihari_notification_channel" "by_id" {
  id = mihari_notification_channel.test.id
}

data "mihari_notification_channel" "by_name" {
  name = mihari_notification_channel.test.name
}
`, name, url)

	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue("data.mihari_notification_channel.by_name", attr("type"), knownvalue.StringExact("webhook")),
		statecheck.ExpectKnownValue("data.mihari_notification_channel.by_name", attr("enabled"), knownvalue.Bool(false)),
		statecheck.ExpectKnownValue("data.mihari_notification_channel.by_name", attr("url"), knownvalue.StringExact(url)),
		statecheck.ExpectKnownValue("data.mihari_notification_channel.by_name", attr("email"), knownvalue.Null()),
		statecheck.ExpectKnownValue("data.mihari_notification_channel.by_name", attr("slack_webhook_url"), knownvalue.Null()),
		statecheck.ExpectSensitiveValue("data.mihari_notification_channel.by_id", attr("url")),
		statecheck.ExpectSensitiveValue("data.mihari_notification_channel.by_name", attr("url")),
	}
	for _, ds := range []string{"data.mihari_notification_channel.by_id", "data.mihari_notification_channel.by_name"} {
		for _, a := range []string{"id", "name", "type", "enabled", "url", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(res, attr(a), ds, attr(a), compare.ValuesSame()))
		}
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{{
			Config:            config,
			ConfigStateChecks: checks,
		}},
	})
}

func TestNotificationChannelDataSource_slackAndEmail(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("ds")
	hook := slackHook(name)
	config := fmt.Sprintf(`
resource "mihari_notification_channel" "slack" {
  name              = "%[1]s-slack"
  type              = "slack"
  slack_webhook_url = %[2]q
}

resource "mihari_notification_channel" "email" {
  name  = "%[1]s-email"
  type  = "email"
  email = "%[1]s@example.com"
}

data "mihari_notification_channel" "slack" {
  id = mihari_notification_channel.slack.id
}

data "mihari_notification_channel" "email" {
  name = mihari_notification_channel.email.name
}
`, name, hook)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.mihari_notification_channel.slack", attr("slack_webhook_url"), knownvalue.StringExact(hook)),
				statecheck.ExpectKnownValue("data.mihari_notification_channel.slack", attr("url"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.mihari_notification_channel.slack", attr("enabled"), knownvalue.Bool(true)),
				statecheck.ExpectSensitiveValue("data.mihari_notification_channel.slack", attr("slack_webhook_url")),
				statecheck.ExpectKnownValue("data.mihari_notification_channel.email", attr("email"), knownvalue.StringExact(name+"@example.com")),
				statecheck.ExpectKnownValue("data.mihari_notification_channel.email", attr("type"), knownvalue.StringExact("email")),
				statecheck.CompareValuePairs("mihari_notification_channel.email", attr("id"),
					"data.mihari_notification_channel.email", attr("id"), compare.ValuesSame()),
			},
		}},
	})
}

func TestNotificationChannelDataSource_errors(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("dup")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      `data "mihari_notification_channel" "x" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `data "mihari_notification_channel" "x" {
  id   = "00000000-0000-4000-8000-000000000000"
  name = "ops"
}`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "mihari_notification_channel" "x" { name = "` + acctest.RandomName("missing") + `" }`,
				ExpectError: regexp.MustCompile(`Notification channel not found`),
			},
			{
				Config:      `data "mihari_notification_channel" "x" { id = "00000000-0000-4000-8000-0000deadbeef" }`,
				ExpectError: regexp.MustCompile(`Notification channel not found`),
			},
			{
				// Names are not unique: a lookup by a shared name is refused.
				Config: fmt.Sprintf(`
resource "mihari_notification_channel" "a" {
  name  = %[1]q
  type  = "email"
  email = "a-%[1]s@example.com"
}

resource "mihari_notification_channel" "b" {
  name  = %[1]q
  type  = "email"
  email = "b-%[1]s@example.com"
}

data "mihari_notification_channel" "x" {
  name       = %[1]q
  depends_on = [mihari_notification_channel.a, mihari_notification_channel.b]
}
`, name),
				ExpectError: regexp.MustCompile(`Ambiguous notification channel name`),
			},
		},
	})
}
