package notification_test

import (
	"context"
	"fmt"
	"regexp"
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
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification/notificationfake"
)

const res = "mihari_notification_channel.test"

func newEnv(t *testing.T) *acctest.Env {
	t.Helper()
	return acctest.New(t, acctest.Domain{
		Resources:   notification.Resources(),
		DataSources: notification.DataSources(),
		Fakes:       []func(*acctest.FakeAPI){notificationfake.Register},
	})
}

// Public, resolvable hosts: the real platform resolves them (SSRF guard)
// but never calls them, as /v1 has no test route.
func slackHook(suffix string) string {
	return "https://hooks.slack.com/services/T0ACCTEST/B0ACCTEST/" + suffix
}

func webhookURL(suffix string) string { return "https://example.com/mihari-acctest/" + suffix }

func slackConfig(name, hook, extra string) string {
	return fmt.Sprintf(`
resource "mihari_notification_channel" "test" {
  name              = %q
  type              = "slack"
  slack_webhook_url = %q
  %s
}
`, name, hook, extra)
}

func webhookConfig(name, url string) string {
	return fmt.Sprintf(`
resource "mihari_notification_channel" "test" {
  name = %q
  type = "webhook"
  url  = %q
}
`, name, url)
}

func emailConfig(name, email string) string {
	return fmt.Sprintf(`
resource "mihari_notification_channel" "test" {
  name  = %q
  type  = "email"
  email = %q
}
`, name, email)
}

func attr(name string) tfjsonpath.Path { return tfjsonpath.New(name) }

// captureID stores the ID of addr after a step.
func captureID(addr string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not found in state", addr)
		}
		*id = rs.Primary.ID
		return nil
	}
}

// checkDestroyed verifies no channel created by the test survives.
func checkDestroyed(env *acctest.Env) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "mihari_notification_channel" {
				continue
			}
			_, err := notification.GetChannel(context.Background(), env.Client, rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("notification channel %s still exists", rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

func TestNotificationChannelResource_slackLifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("chan")
	hook1, hook2 := slackHook(name+"-1"), slackHook(name+"-2")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: slackConfig(name, hook1, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionCreate),
					plancheck.ExpectSensitiveValue(res, attr("slack_webhook_url")),
					plancheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
					plancheck.ExpectUnknownValue(res, attr("id")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(res, attr("type"), knownvalue.StringExact("slack")),
					statecheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(res, attr("slack_webhook_url"), knownvalue.StringExact(hook1)),
					statecheck.ExpectKnownValue(res, attr("email"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, attr("created_at"), knownvalue.NotNull()),
					statecheck.ExpectSensitiveValue(res, attr("slack_webhook_url")),
				},
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  res,
				ImportState:   true,
				ImportStateId: "not-a-uuid",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
			{
				// In-place update of every mutable attribute.
				Config: slackConfig(name+"-renamed", hook2, "enabled = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(false)),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(res, attr("slack_webhook_url"), knownvalue.StringExact(hook2)),
				},
			},
			{
				// Removing `enabled` from the configuration re-enables the channel.
				Config: slackConfig(name+"-renamed", hook2, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
				},
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestNotificationChannelResource_webhookUpdate(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("hook")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(name, webhookURL(name+"/one")),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("type"), knownvalue.StringExact("webhook")),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.StringExact(webhookURL(name+"/one"))),
					statecheck.ExpectKnownValue(res, attr("slack_webhook_url"), knownvalue.Null()),
					statecheck.ExpectSensitiveValue(res, attr("url")),
				},
			},
			{
				Config: webhookConfig(name, webhookURL(name+"/two")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
					plancheck.ExpectSensitiveValue(res, attr("url")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.StringExact(webhookURL(name+"/two"))),
				},
			},
			{
				// The platform's SSRF guard refuses private addresses on update too.
				Config:      webhookConfig(name, "https://192.168.10.20/hook"),
				ExpectError: regexp.MustCompile(`(?s)Unable to update notification channel.*HTTP 400`),
			},
			{
				// The refused update left the channel (and the state) unchanged.
				Config: webhookConfig(name, webhookURL(name+"/two")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestNotificationChannelResource_typeChangeReplaces(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("swap")
	email := name + "@example.com"
	newID := statecheck.CompareValue(compare.ValuesDiffer())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: emailConfig(name, email),
				ConfigStateChecks: []statecheck.StateCheck{
					newID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("type"), knownvalue.StringExact("email")),
					statecheck.ExpectKnownValue(res, attr("email"), knownvalue.StringExact(email)),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.Null()),
				},
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Same type, new address: in place.
				Config: emailConfig(name, "second-"+email),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, attr("email"), knownvalue.StringExact("second-"+email)),
				},
			},
			{
				Config: webhookConfig(name, webhookURL(name)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					newID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("type"), knownvalue.StringExact("webhook")),
					statecheck.ExpectKnownValue(res, attr("email"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.StringExact(webhookURL(name))),
				},
			},
			{
				Config: slackConfig(name, slackHook(name), ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					newID.AddStateValue(res, attr("id")),
					statecheck.ExpectKnownValue(res, attr("url"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, attr("slack_webhook_url"), knownvalue.StringExact(slackHook(name))),
				},
			},
		},
	})
}

func TestNotificationChannelResource_disappears(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("gone")
	cfg := emailConfig(name, name+"@example.com")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  captureID(res, &id),
			},
			{
				// Deleted outside Terraform (web UI): the refresh drops it and
				// the plan re-creates it.
				PreConfig: func() {
					if err := notification.DeleteChannel(context.Background(), env.Client, id); err != nil {
						t.Fatalf("deleting channel out of band: %v", err)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionCreate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, attr("id"), knownvalue.NotNull()),
				},
			},
		},
	})
}

func TestNotificationChannelResource_outOfBandChange(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("drift")
	cfg := webhookConfig(name, webhookURL(name))
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  captureID(res, &id),
			},
			{
				// Renamed, disabled and re-pointed in the web UI: Terraform
				// reverts all three in place.
				PreConfig: func() {
					_, err := notification.UpdateChannel(context.Background(), env.Client, id, notification.UpdateChannelRequest{
						Name:    name + "-ui",
						Enabled: client.Value(false),
						Config:  notification.ChannelConfig{URL: ptr(webhookURL(name + "/ui"))},
					})
					if err != nil {
						t.Fatalf("updating channel out of band: %v", err)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(res, attr("name"), knownvalue.StringExact(name)),
					plancheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
					plancheck.ExpectKnownValue(res, attr("url"), knownvalue.StringExact(webhookURL(name))),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(res, attr("enabled"), knownvalue.Bool(true)),
				},
			},
		},
	})
}

func TestNotificationChannelResource_validation(t *testing.T) {
	env := newEnv(t)
	cases := []struct {
		name   string
		config string
		want   string
	}{
		{
			name: "destination of another type",
			config: `resource "mihari_notification_channel" "test" {
  name  = "x"
  type  = "slack"
  email = "a@example.com"
}`,
			want: `Attribute not allowed for this channel type`,
		},
		{
			name: "missing destination",
			config: `resource "mihari_notification_channel" "test" {
  name = "x"
  type = "email"
}`,
			want: `Missing channel destination`,
		},
		{
			name: "two destinations",
			config: `resource "mihari_notification_channel" "test" {
  name              = "x"
  type              = "webhook"
  url               = "https://example.com/hook"
  slack_webhook_url = "https://hooks.slack.com/services/T/B/x"
}`,
			want: `Invalid Attribute Combination`,
		},
		{
			name: "unknown type",
			config: `resource "mihari_notification_channel" "test" {
  name  = "x"
  type  = "teams"
  email = "a@example.com"
}`,
			want: `value must be one of`,
		},
		{
			name: "plain http",
			config: `resource "mihari_notification_channel" "test" {
  name = "x"
  type = "webhook"
  url  = "http://example.com/hook"
}`,
			want: `(?s)must be an https:// URL.*not shown`,
		},
		{
			name: "credentials in url",
			config: `resource "mihari_notification_channel" "test" {
  name              = "x"
  type              = "slack"
  slack_webhook_url = "https://user:secret@hooks.slack.com/services/T/B/x"
}`,
			want: `embeds credentials`,
		},
		{
			name: "padded name",
			config: `resource "mihari_notification_channel" "test" {
  name  = " ops "
  type  = "email"
  email = "a@example.com"
}`,
			want: `leading or trailing whitespace`,
		},
		{
			name: "empty name",
			config: `resource "mihari_notification_channel" "test" {
  name  = ""
  type  = "email"
  email = "a@example.com"
}`,
			want: `UTF-8 character count must be between 1 and 255`,
		},
		{
			name: "invalid email",
			config: `resource "mihari_notification_channel" "test" {
  name  = "x"
  type  = "email"
  email = "not-an-email"
}`,
			want: `must be a valid email address`,
		},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, tc := range cases {
		steps = append(steps, resource.TestStep{
			Config:      tc.config,
			ExpectError: regexp.MustCompile(tc.want),
		})
	}
	env.Test(resource.TestCase{Steps: steps})
}

// The platform resolves the host and refuses non-public addresses: the 400
// surfaces as an apply error and nothing is left in the state.
func TestNotificationChannelResource_apiRejectsNonPublicURL(t *testing.T) {
	env := newEnv(t)
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      webhookConfig(acctest.RandomName("ssrf"), "https://10.0.0.1/hook"),
				ExpectError: regexp.MustCompile(`(?s)Unable to create notification channel.*HTTP 400`),
			},
			{
				Config:      slackConfig(acctest.RandomName("ssrf"), "https://localhost/services/T/B/x", ""),
				ExpectError: regexp.MustCompile(`(?s)Unable to create notification channel.*HTTP 400`),
			},
			{
				Config:      webhookConfig(acctest.RandomName("ssrf"), "https://169.254.169.254/latest/meta-data"),
				ExpectError: regexp.MustCompile(`(?s)Unable to create notification channel.*HTTP 400`),
			},
		},
	})
}

func ptr(s string) *string { return &s }
