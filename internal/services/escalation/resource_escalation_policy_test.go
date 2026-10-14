package escalation_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation/escalationfake"
)

const policyAddr = "mihari_escalation_policy.test"

func newEnv(t *testing.T) *acctest.Env {
	t.Helper()
	return acctest.New(t, acctest.Domain{
		Resources:   escalation.Resources(),
		DataSources: escalation.DataSources(),
		Fakes:       []func(*acctest.FakeAPI){escalationfake.Register},
	})
}

func memberConfig(name, email string) string {
	return fmt.Sprintf("data \"mihari_member\" %q {\n  email = %q\n}\n", name, email)
}

// labelOf is the label the API resolves for the test user (exact in the fake).
func labelOf(env *acctest.Env, fakeName string) knownvalue.Check {
	if env.Real {
		return knownvalue.NotNull()
	}
	return knownvalue.StringExact(fakeName)
}

func stepPath(i int) tfjsonpath.Path { return tfjsonpath.New("steps").AtSliceIndex(i) }

func targetPath(i, j int) tfjsonpath.Path {
	return stepPath(i).AtMapKey("targets").AtSliceIndex(j)
}

// checkDestroyed asserts no policy of the state survives destroy.
func checkDestroyed(env *acctest.Env) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "mihari_escalation_policy" {
				continue
			}
			_, err := escalation.GetEscalationPolicy(context.Background(), env.Client, rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("escalation policy %s still exists", rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

func TestEscalationPolicyResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("esc")
	member := memberConfig("a", env.UserEmail())

	created := member + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name        = %q
  description = "Primary ladder"

  steps = [
    {
      methods = ["push", "email"]
      targets = [{ type = "user", id = data.mihari_member.a.user_id }]
    },
    {
      delay_minutes = 15
      methods       = ["email"]
      targets       = [{ type = "everyone" }]
    },
  ]
}
`, name)

	// Rename, new description, steps reordered, a target added, methods changed.
	updated := member + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name        = "%s-renamed"
  description = "Reordered ladder"

  steps = [
    {
      methods = ["email"]
      targets = [{ type = "everyone" }]
    },
    {
      delay_minutes = 10
      methods       = ["push", "email"]
      targets = [
        { type = "user", id = data.mihari_member.a.user_id },
        { type = "everyone" },
      ]
    },
  ]
}
`, name)

	// Optional attributes removed: description, methods, delay_minutes.
	cleared := member + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name = "%s-renamed"

  steps = [
    {
      targets = [{ type = "user", id = data.mihari_member.a.user_id }]
    },
  ]
}
`, name)

	// No step at all.
	noSteps := fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name = "%s-renamed"
}
`, name)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: created,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^[0-9a-f-]{36}$`))),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("description"), knownvalue.StringExact("Primary ladder")),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("steps"), knownvalue.ListSizeExact(2)),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("delay_minutes"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("methods"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("email"), knownvalue.StringExact("push"),
					})),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("channel_ids"), knownvalue.SetSizeExact(0)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("type"), knownvalue.StringExact("user")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("label"), labelOf(env, "Olivia Owner")),
					statecheck.ExpectKnownValue(policyAddr, stepPath(1).AtMapKey("delay_minutes"), knownvalue.Int64Exact(15)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(1, 0).AtMapKey("type"), knownvalue.StringExact("everyone")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(1, 0).AtMapKey("id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(policyAddr, targetPath(1, 0).AtMapKey("label"), knownvalue.StringExact("Everyone on-call")),
				},
			},
			{
				// Re-planning the same configuration is a no-op (no perpetual diff).
				Config: created,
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
				Config: updated,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("description"), knownvalue.StringExact("Reordered ladder")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("type"), knownvalue.StringExact("everyone")),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("methods"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("email"),
					})),
					statecheck.ExpectKnownValue(policyAddr, stepPath(1).AtMapKey("delay_minutes"), knownvalue.Int64Exact(10)),
					statecheck.ExpectKnownValue(policyAddr, stepPath(1).AtMapKey("targets"), knownvalue.ListSizeExact(2)),
					statecheck.ExpectKnownValue(policyAddr, targetPath(1, 0).AtMapKey("label"), labelOf(env, "Olivia Owner")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(1, 1).AtMapKey("label"), knownvalue.StringExact("Everyone on-call")),
				},
			},
			{
				ResourceName:      policyAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: cleared,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("steps"), knownvalue.ListSizeExact(1)),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("delay_minutes"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("methods"), knownvalue.SetSizeExact(0)),
				},
				Check: checkRemote(env, func(p *escalation.EscalationPolicy) error {
					if p.Description != nil {
						return fmt.Errorf("description = %q, want null", *p.Description)
					}
					if len(p.Steps) != 1 || len(p.Steps[0].Methods) != 0 || p.Steps[0].DelayMinutes != 0 {
						return fmt.Errorf("steps = %+v, want one step without methods nor delay", p.Steps)
					}
					return nil
				}),
			},
			{
				Config: noSteps,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("steps"), knownvalue.Null()),
				},
				Check: checkRemote(env, func(p *escalation.EscalationPolicy) error {
					if len(p.Steps) != 0 {
						return fmt.Errorf("steps = %+v, want none", p.Steps)
					}
					return nil
				}),
			},
			{
				ResourceName:      policyAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Steps can be added back to an empty policy.
				Config: created,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("steps"), knownvalue.ListSizeExact(2)),
				},
			},
		},
	})
}

// words matches a message whatever the line wrapping of Terraform's output.
func words(msg string) *regexp.Regexp {
	parts := strings.Fields(msg)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile(strings.Join(parts, `\s+`))
}

// checkRemote reads the policy of the state from the API and runs fn on it.
func checkRemote(env *acctest.Env, fn func(*escalation.EscalationPolicy) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[policyAddr]
		if !ok {
			return fmt.Errorf("%s not in state", policyAddr)
		}
		p, err := escalation.GetEscalationPolicy(context.Background(), env.Client, rs.Primary.ID)
		if err != nil {
			return err
		}
		return fn(p)
	}
}

// captureID stores the policy ID of the state in *id.
func captureID(id *string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(policyAddr, "id", func(v string) error {
		*id = v
		return nil
	})
}

func TestEscalationPolicyResource_twoMembers(t *testing.T) {
	env := newEnv(t)
	second := env.SecondUserEmail()
	if second == "" {
		t.Skip(acctest.EnvSecondUserEmail + " is not set")
	}
	name := acctest.RandomName("esc")
	config := memberConfig("a", env.UserEmail()) + memberConfig("b", second) + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name = %q
  steps = [{
    methods = ["email"]
    targets = [
      { type = "user", id = data.mihari_member.b.user_id },
      { type = "user", id = data.mihari_member.a.user_id },
    ]
  }]
}
`, name)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					// Targets keep the configured order.
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 0).AtMapKey("label"), labelOf(env, "Rémi Responder")),
					statecheck.ExpectKnownValue(policyAddr, targetPath(0, 1).AtMapKey("label"), labelOf(env, "Olivia Owner")),
				},
			},
			{
				ResourceName:      policyAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestEscalationPolicyResource_memberOffboardingIsDrift(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("removes a member from the fake organization")
	}
	env := newEnv(t)
	config := memberConfig("a", env.UserEmail()) + memberConfig("b", env.SecondUserEmail()) + `
resource "mihari_escalation_policy" "test" {
  name = "offboarding"
  steps = [{
    targets = [
      { type = "user", id = data.mihari_member.a.user_id },
      { type = "user", id = data.mihari_member.b.user_id },
    ]
  }]
}
`
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{Config: config},
			{
				// The responder leaves: the platform scrubs them from every step.
				PreConfig: func() {
					env.Fake.Do(func() {
						kept := env.Fake.Members[:0:0]
						for _, m := range env.Fake.Members {
							if m.Email != acctest.FakeResponderEmail {
								kept = append(kept, m)
							}
						}
						env.Fake.Members = kept
					})
				},
				// The member data source now fails too; plan the policy alone.
				Config: `
resource "mihari_escalation_policy" "test" {
  name = "offboarding"
  steps = [{
    targets = [
      { type = "user", id = "` + acctest.FakeOwnerUserID + `" },
      { type = "user", id = "` + acctest.FakeResponderID + `" },
    ]
  }]
}
`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
			},
		},
	})
}

func TestEscalationPolicyResource_outOfBandChanges(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("esc")
	config := memberConfig("a", env.UserEmail()) + fmt.Sprintf(`
resource "mihari_escalation_policy" "test" {
  name = %q
  steps = [{
    delay_minutes = 5
    methods       = ["email"]
    targets       = [{ type = "user", id = data.mihari_member.a.user_id }]
  }]
}
`, name)

	var id string
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config, Check: captureID(&id)},
			{
				// Someone edits the policy in the web UI: Terraform restores it in place.
				PreConfig: func() {
					_, err := escalation.UpdateEscalationPolicy(context.Background(), env.Client, id, escalation.PolicyRequest{
						Name:        name + "-ui",
						Description: client.Value("edited in the UI"),
						Steps: []escalation.StepInput{{
							DelayMinutes: 30,
							Targets:      []escalation.TargetInput{{Type: escalation.TargetEveryone}},
							Methods:      []string{"push"},
							ChannelIDs:   []string{},
						}},
					})
					if err != nil {
						t.Fatalf("out-of-band update: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(policyAddr, tfjsonpath.New("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(policyAddr, stepPath(0).AtMapKey("delay_minutes"), knownvalue.Int64Exact(5)),
				},
			},
			{
				// Someone deletes the policy: Terraform plans to create it again.
				PreConfig: func() {
					if err := escalation.DeleteEscalationPolicy(context.Background(), env.Client, id); err != nil {
						t.Fatalf("out-of-band delete: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestEscalationPolicyResource_validation(t *testing.T) {
	env := newEnv(t)
	const unknownUUID = "0f0f0f0f-0000-4000-8000-00000000abcd"
	policy := func(steps string) string {
		return fmt.Sprintf("resource \"mihari_escalation_policy\" \"test\" {\n  name = \"invalid\"\n  steps = %s\n}\n", steps)
	}
	manySteps := make([]string, 21)
	for i := range manySteps {
		manySteps[i] = `{ targets = [{ type = "everyone" }] }`
	}
	manyTargets := make([]string, 51)
	for i := range manyTargets {
		manyTargets[i] = `{ type = "everyone" }`
	}

	// The API rejects unknown references with a 400 naming the field and the value.
	rejected := `answered\s+HTTP\s+400[\s\S]*` + regexp.QuoteMeta(unknownUUID)
	cases := []struct {
		config string
		err    *regexp.Regexp
	}{
		{policy(`[{ targets = [{ type = "user" }] }]`), words("Missing target id")},
		{policy(`[{ targets = [{ type = "schedule" }] }]`), words("Missing target id")},
		{policy(`[{ targets = [{ type = "everyone", id = "` + unknownUUID + `" }] }]`), words("Unexpected target id")},
		{policy(`[{ targets = [{ type = "team" }] }]`), words("value must be one of")},
		{policy(`[{ targets = [] }]`), words("must contain at least 1 elements")},
		{policy(`[{ targets = [` + strings.Join(manyTargets, ", ") + `] }]`), words("at most 50 elements, got: 51")},
		{policy(`[` + strings.Join(manySteps, ", ") + `]`), words("at most 20 elements, got: 21")},
		{policy(`[{ delay_minutes = 10081, targets = [{ type = "everyone" }] }]`), words("must be between 0 and 10080")},
		{policy(`[{ methods = ["pager"], targets = [{ type = "everyone" }] }]`), words("value must be one of")},
		{policy(`[{ channel_ids = ["not-a-uuid"], targets = [{ type = "everyone" }] }]`), words("must be a UUID in lower-case")},
		{policy(`[{ targets = [{ type = "user", id = "0F0F0F0F-0000-4000-8000-00000000ABCD" }] }]`), words("must be a UUID in lower-case")},
		{`resource "mihari_escalation_policy" "test" { name = " padded " }`, words("must not start or end with whitespace")},
		{`resource "mihari_escalation_policy" "test" { name = "" }`, words("character count must be between 1 and 255, got: 0")},
		{`resource "mihari_escalation_policy" "test" {
  name        = "empty description"
  description = ""
}`, words("character count must be between 1 and 2000, got: 0")},
		{policy(`[{ targets = [{ type = "user", id = "` + unknownUUID + `" }] }]`), regexp.MustCompile(rejected)},
		{policy(`[{ targets = [{ type = "schedule", id = "` + unknownUUID + `" }] }]`), regexp.MustCompile(rejected)},
		{policy(`[{ channel_ids = ["` + unknownUUID + `"], targets = [{ type = "everyone" }] }]`), regexp.MustCompile(rejected)},
	}
	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{Config: c.config, ExpectError: c.err})
	}
	env.Test(resource.TestCase{Steps: steps})
}

func TestEscalationPolicyResource_importInvalidID(t *testing.T) {
	env := newEnv(t)
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{{
			Config:        `resource "mihari_escalation_policy" "test" { name = "imported" }`,
			ResourceName:  policyAddr,
			ImportState:   true,
			ImportStateId: "not-a-uuid",
			ExpectError:   words("Invalid import ID"),
		}},
	})
}

func TestEscalationPolicyResource_freePlan(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("switches the fake organization to the Free plan")
	}
	env := newEnv(t)
	escalationfake.SetPlan(env.Fake, escalationfake.PlanFree)

	first := `
resource "mihari_escalation_policy" "test" {
  name  = "free"
  steps = [{ methods = %s, targets = [{ type = "everyone" }] }]
}
`
	second := fmt.Sprintf(first, `["email"]`) + `
resource "mihari_escalation_policy" "second" { name = "second" }
`
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: fmt.Sprintf(first, `["sms", "email"]`), ExpectError: words("is a Platform feature")},
			{Config: fmt.Sprintf(first, `["email"]`)},
			{Config: second, ExpectError: words("Escalation policies limit (1) on the Free plan")},
		},
	})
}
