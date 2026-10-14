package organization_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

func TestMemberDataSource(t *testing.T) {
	env := acctest.New(t, acctest.Domain{})
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: `data "mihari_member" "me" { email = "` + env.UserEmail() + `" }`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.mihari_member.me", tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue("data.mihari_member.me", tfjsonpath.New("user_id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue("data.mihari_member.me", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				},
			},
			{
				// Case-insensitive.
				Config: `data "mihari_member" "me" { email = "` + upper(env.UserEmail()) + `" }`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.mihari_member.me", tfjsonpath.New("user_id"), knownvalue.NotNull()),
				},
			},
			{
				Config:      `data "mihari_member" "nobody" { email = "nobody-` + acctest.RandomName("x") + `@example.com" }`,
				ExpectError: regexp.MustCompile(`Member not found`),
			},
		},
	})
}

func TestMemberDataSource_invitedHasNoUserID(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("relies on the fake's seeded pending invitation")
	}
	env := acctest.New(t, acctest.Domain{})
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{{
			Config: `data "mihari_member" "inv" { email = "` + acctest.FakeInvitedEmail + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.mihari_member.inv", tfjsonpath.New("user_id"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.mihari_member.inv", tfjsonpath.New("status"), knownvalue.StringExact("invited")),
			},
		}},
	})
}

func TestMembersDataSource(t *testing.T) {
	env := acctest.New(t, acctest.Domain{})
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{{
			Config: `
data "mihari_members" "all" {}
data "mihari_members" "active" { status = "active" }
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.mihari_members.all", tfjsonpath.New("members"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue("data.mihari_members.active", tfjsonpath.New("members").AtSliceIndex(0).AtMapKey("status"), knownvalue.StringExact("active")),
			},
		}},
	})
}

func TestRegionsDataSource(t *testing.T) {
	env := acctest.New(t, acctest.Domain{})
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue("data.mihari_regions.enabled", tfjsonpath.New("codes"), knownvalue.ListPartial(map[int]knownvalue.Check{
			0: knownvalue.StringExact("EU-WEST-1"),
		})),
	}
	if !env.Real {
		checks = append(checks,
			statecheck.ExpectKnownValue("data.mihari_regions.enabled", tfjsonpath.New("codes"), knownvalue.ListSizeExact(1)),
			statecheck.ExpectKnownValue("data.mihari_regions.all", tfjsonpath.New("codes"), knownvalue.ListSizeExact(2)),
		)
	}
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{{
			Config: `
data "mihari_regions" "enabled" {}
data "mihari_regions" "all" { enabled_only = false }
`,
			ConfigStateChecks: checks,
		}},
	})
}

func upper(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'a' && r <= 'z' {
			out[i] = r - 32
		}
	}
	return string(out)
}
