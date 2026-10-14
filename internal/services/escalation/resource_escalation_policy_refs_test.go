package escalation_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation/escalationfake"
)

// Stand-ins for objects owned by the on-call and notification domains: this
// package cannot create them, so the fake answers their lookups directly.
// The cross-domain integration test exercises the real resources.
const (
	stubScheduleID   = "5c4ed01e-0000-4000-8000-000000000001"
	stubScheduleName = "Primary rotation"
	stubChannelA     = "c4a77e10-0000-4000-8000-00000000000a"
	stubChannelB     = "c4a77e10-0000-4000-8000-00000000000b"
)

// newStubEnv is newEnv plus the on_call_schedule and notification_channel
// lookups the escalation fake validates references against. channels is
// read and written under the fake's lock (env.Fake.Do).
func newStubEnv(t *testing.T, channels map[string]string) *acctest.Env {
	t.Helper()
	return acctest.New(t, acctest.Domain{
		Resources:   escalation.Resources(),
		DataSources: escalation.DataSources(),
		Fakes: []func(*acctest.FakeAPI){
			escalationfake.Register,
			func(f *acctest.FakeAPI) {
				f.RegisterLookup("on_call_schedule", func(id string) (string, bool) {
					return stubScheduleName, id == stubScheduleID
				})
				f.RegisterLookup("notification_channel", func(id string) (string, bool) {
					name, ok := channels[id]
					return name, ok
				})
			},
		},
	})
}

func TestEscalationPolicyResource_scheduleAndChannels(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("uses stand-in on-call schedule and notification channel IDs of the fake")
	}
	channels := map[string]string{stubChannelA: "ops-slack", stubChannelB: "ops-mail"}
	env := newStubEnv(t, channels)
	name := acctest.RandomName("esc-refs")

	policy := func(channelIDs string) string {
		return memberConfig("a", env.UserEmail()) + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name = %q
  steps = [{
    # Listed out of the API's order (call, sms, email, push / ascending IDs):
    # sets, so the canonical order the API answers is not a diff.
    methods     = ["push", "email", "call"]
    channel_ids = %s
    targets = [
      { type = "schedule", id = %q },
      { type = "user", id = data.mihari_member.a.user_id },
    ]
  }]
}
`, name, channelIDs, stubScheduleID)
	}
	both := policy(fmt.Sprintf("[%q, %q]", stubChannelB, stubChannelA))
	onlyA := policy(fmt.Sprintf("[%q]", stubChannelA))

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: both,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("channel_ids"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact(stubChannelA), knownvalue.StringExact(stubChannelB),
					})),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("methods"), knownvalue.SetSizeExact(3)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("type"), knownvalue.StringExact("schedule")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("id"), knownvalue.StringExact(stubScheduleID)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("label"), knownvalue.StringExact(stubScheduleName)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 1).AtMapKey("label"), knownvalue.StringExact("Olivia Owner")),
				},
				// The on-call domain asks who targets a schedule before deleting it (409).
				Check: func(_ *terraform.State) error {
					var refs []string
					env.Fake.Do(func() { refs = env.Fake.ReferencedBy("on_call_schedule", stubScheduleID) })
					if len(refs) != 1 || refs[0] != name {
						return fmt.Errorf("policies referencing the schedule = %v, want [%s]", refs, name)
					}
					return nil
				},
			},
			{
				Config: both,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      policyAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// A channel deleted outside Terraform disappears from the step:
				// the refresh shows the drift and the plan puts it back.
				PreConfig: func() {
					env.Fake.Do(func() { delete(channels, stubChannelB) })
				},
				Config:             both,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: onlyA,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("channel_ids"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact(stubChannelA),
					})),
				},
			},
			{
				// Re-adding the deleted channel is refused by the API (unknown reference).
				Config:      both,
				ExpectError: words("unknown notification channel " + stubChannelB),
			},
		},
	})
}
