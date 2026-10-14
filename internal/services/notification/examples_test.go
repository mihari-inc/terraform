package notification_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	resourceExample   = "../../../examples/resources/mihari_notification_channel/resource.tf"
	dataSourceExample = "../../../examples/data-sources/mihari_notification_channel/data-source.tf"
)

// The registry examples must apply cleanly: they are documentation users copy.
func TestExamples(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("the examples use fixed names and IDs; checked against the fake only")
	}
	env := newEnv(t)
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				ConfigFile: config.StaticFile(resourceExample),
				ConfigVariables: config.Variables{
					"slack_webhook_url": config.StringVariable("https://hooks.slack.com/services/T000/B000/example"),
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("mihari_notification_channel.incident_bot", attr("enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue("mihari_notification_channel.ops_slack", attr("enabled"), knownvalue.Bool(true)),
				},
			},
			{
				// Schema-valid (no "Unsupported argument"): it only fails
				// because the example ID does not exist in the fake.
				ConfigFile:  config.StaticFile(dataSourceExample),
				ExpectError: regexp.MustCompile(`Notification channel not found`),
			},
		},
	})
}
