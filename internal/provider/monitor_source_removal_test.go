package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// Destroying a linked telemetry source, unsetting data_source_ids and
// renaming the monitor in ONE apply: Terraform destroys the source first and
// the platform cascades its link away, so the monitor update must accept the
// links the API answers instead of the prior ones copied into the plan.
func TestIntegration_monitorLinkedSourceDestroyedInTheSameApply(t *testing.T) {
	env := acctest.New(t, wholeProvider())
	name := acctest.RandomName("link")
	const monitor = "mihari_monitor.m"

	source := fmt.Sprintf(`
resource "mihari_telemetry_source" "t" {
  name = %q
}
`, name+" logs")
	monitorCfg := func(monitorName, extra string) string {
		return fmt.Sprintf(`
resource "mihari_monitor" "m" {
  name   = %q
  type   = "http"
  target = "https://example.com/"
  %s
}
`, monitorName, extra)
	}
	renamed := monitorCfg(name+" renamed", "")

	env.Test(resource.TestCase{
		CheckDestroy: checkAllDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: source + monitorCfg(name, `data_source_ids = [mihari_telemetry_source.t.id]`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(monitor, tfjsonpath.New("data_source_ids"), knownvalue.SetSizeExact(1)),
				},
			},
			{
				Config: renamed,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("mihari_telemetry_source.t", plancheck.ResourceActionDestroy),
					plancheck.ExpectResourceAction(monitor, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(monitor, tfjsonpath.New("name"), knownvalue.StringExact(name+" renamed")),
					statecheck.ExpectKnownValue(monitor, tfjsonpath.New("data_source_ids"), knownvalue.SetSizeExact(0)),
				},
			},
			{
				// Converged: nothing left to change.
				Config: renamed,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}
