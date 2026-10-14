package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// scheduleAndPolicy renders a schedule (optionally create_before_destroy) and
// a policy whose only target is targetHCL. withSchedule=false drops the
// schedule block, as a user removing it from the configuration would.
func scheduleAndPolicy(env *acctest.Env, name string, withSchedule, cbd bool, targetHCL string) string {
	cfg := fmt.Sprintf(`
data "mihari_member" "me" {
  email = %q
}

resource "mihari_escalation_policy" "p" {
  name = %q
  steps = [{
    delay_minutes = 0
    methods       = ["email"]
    targets       = [%s]
  }]
}
`, env.UserEmail(), name+" policy", targetHCL)
	if !withSchedule {
		return cfg
	}
	lifecycle := ""
	if cbd {
		lifecycle = "\n  lifecycle {\n    create_before_destroy = true\n  }"
	}
	return cfg + fmt.Sprintf(`
resource "mihari_on_call_schedule" "s" {
  name          = %q
  start         = "2026-01-05T08:00:00Z"
  rotation_type = "daily"
  participants  = [data.mihari_member.me.user_id]%s
}
`, name+" schedule", lifecycle)
}

const (
	scheduleTarget = `{ type = "schedule", id = mihari_on_call_schedule.s.id }`
	everyoneTarget = `{ type = "everyone" }`
)

// wrapped matches words across Terraform's line wrapping of diagnostics.
func wrapped(pattern string) *regexp.Regexp {
	return regexp.MustCompile(strings.ReplaceAll(pattern, " ", `\s+`))
}

// Removing a schedule and the policy reference to it in ONE change: Terraform
// destroys the schedule before it updates the policy (the update depends on
// the destroy of an object it referenced in state), so the API answers 409.
// The diagnostic must say so and give both ways out; the two-apply one works.
func TestIntegration_scheduleRemovedWithItsPolicyReference(t *testing.T) {
	env := acctest.New(t, wholeProvider())
	name := acctest.RandomName("rm")

	env.Test(resource.TestCase{
		CheckDestroy: checkAllDestroyed(env),
		Steps: []resource.TestStep{
			{Config: scheduleAndPolicy(env, name, true, false, scheduleTarget)},
			{
				Config: scheduleAndPolicy(env, name, false, false, everyoneTarget),
				ExpectError: wrapped(`(?s)Unable to delete on-call schedule.*HTTP 409.*` +
					`Terraform destroys the schedule before it updates the policies.*` +
					`terraform apply -target=mihari_escalation_policy\.<name>.*` +
					`lifecycle \{ create_before_destroy = true \}`),
			},
			{
				// Way out 1: the policy change first (what -target does)...
				Config: scheduleAndPolicy(env, name, true, false, everyoneTarget),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("mihari_escalation_policy.p", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("mihari_on_call_schedule.s", plancheck.ResourceActionNoop),
				}},
			},
			{
				// ...then the deletion.
				Config: scheduleAndPolicy(env, name, false, false, everyoneTarget),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("mihari_on_call_schedule.s", plancheck.ResourceActionDestroy),
				}},
			},
		},
	})
}

// Way out 2: with create_before_destroy recorded in state, Terraform updates
// the policies first, and the same one-change removal applies cleanly.
func TestIntegration_scheduleRemovalWithCreateBeforeDestroy(t *testing.T) {
	env := acctest.New(t, wholeProvider())
	name := acctest.RandomName("rm")

	env.Test(resource.TestCase{
		CheckDestroy: checkAllDestroyed(env),
		Steps: []resource.TestStep{
			{Config: scheduleAndPolicy(env, name, true, true, scheduleTarget)},
			{
				Config: scheduleAndPolicy(env, name, false, false, everyoneTarget),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("mihari_escalation_policy.p", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("mihari_on_call_schedule.s", plancheck.ResourceActionDestroy),
				}},
			},
		},
	})
}
