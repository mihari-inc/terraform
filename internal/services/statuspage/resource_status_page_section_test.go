package statuspage_test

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

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
)

const (
	sectionA = "mihari_status_page_section.a"
	sectionB = "mihari_status_page_section.b"
)

// sectionsConfig is a page with two sections; b is created after a so the
// appended positions are deterministic.
func sectionsConfig(name, slug, a, b string) string {
	return pageConfig(name, slug, "") + fmt.Sprintf(`
resource "mihari_status_page_section" "a" {
  status_page_id = mihari_status_page.test.id
%s
}

resource "mihari_status_page_section" "b" {
  status_page_id = mihari_status_page.test.id
%s
  depends_on = [mihari_status_page_section.a]
}
`, a, b)
}

func TestStatusPageSectionResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	sameA := statecheck.CompareValue(compare.ValuesSame())
	var pageID, idA string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: sectionsConfig(name, slug, `  title = "Core"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionCreate),
					plancheck.ExpectKnownValue(sectionA, attr("collapsible"), knownvalue.Bool(true)),
					plancheck.ExpectUnknownValue(sectionA, attr("position")),
				}},
				Check: resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), captureID(sectionA, &idA)),
				ConfigStateChecks: []statecheck.StateCheck{
					sameA.AddStateValue(sectionA, attr("id")),
					statecheck.ExpectKnownValue(sectionA, attr("title"), knownvalue.StringExact("Core")),
					statecheck.ExpectKnownValue(sectionA, attr("collapsible"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sectionA, attr("created_at"), knownvalue.NotNull()),
					// Appended in creation order.
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(sectionB, attr("position"), knownvalue.Int64Exact(1)),
					statecheck.CompareValuePairs(sectionA, attr("status_page_id"), pageRes, attr("id"), compare.ValuesSame()),
				},
			},
			{
				ResourceName:      sectionA,
				ImportState:       true,
				ImportStateIdFunc: childImportID(sectionA),
				ImportStateVerify: true,
			},
			{
				ResourceName:  sectionA,
				ImportState:   true,
				ImportStateId: "only-one-part",
				ExpectError:   expectError(`Invalid import ID[\s\S]*<status_page_id>/<section_id>`),
			},
			{
				ResourceName:  sectionA,
				ImportState:   true,
				ImportStateId: "not-a-uuid/also-not",
				ExpectError:   expectError(`both parts are UUIDs`),
			},
			{
				// The web editor reorders unmanaged positions: no drift.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateSection(ctx, env.Client, pageID, idA, statuspage.SectionRequest{
						Position: client.Value(int64(7)),
					})
					return err
				}),
				Config: sectionsConfig(name, slug, `  title = "Core"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(7)),
				},
			},
			{
				// In-place update of every attribute; siblings keep their position.
				Config: sectionsConfig(name, slug, `
  title       = "Core services"
  collapsible = false
  position    = 1
`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(sectionB, plancheck.ResourceActionNoop),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameA.AddStateValue(sectionA, attr("id")),
					statecheck.ExpectKnownValue(sectionA, attr("title"), knownvalue.StringExact("Core services")),
					statecheck.ExpectKnownValue(sectionA, attr("collapsible"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(1)),
					statecheck.ExpectKnownValue(sectionB, attr("position"), knownvalue.Int64Exact(1)),
				},
			},
			{
				ResourceName:      sectionA,
				ImportState:       true,
				ImportStateIdFunc: childImportID(sectionA),
				ImportStateVerify: true,
			},
			{
				// A managed position is restored after a reorder in the UI.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateSection(ctx, env.Client, pageID, idA, statuspage.SectionRequest{
						Position: client.Value(int64(0)),
					})
					return err
				}),
				Config: sectionsConfig(name, slug, `
  title       = "Core services"
  collapsible = false
  position    = 1
`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(1)),
				}},
			},
			{
				// Unsetting collapsible restores the default; unsetting
				// position leaves it as it is (no longer managed).
				Config: sectionsConfig(name, slug, `  title = "Core services"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(sectionA, attr("collapsible"), knownvalue.Bool(true)),
					// Left to the web UI: not predicted by an update, kept by the apply.
					plancheck.ExpectUnknownValue(sectionA, attr("position")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameA.AddStateValue(sectionA, attr("id")),
					statecheck.ExpectKnownValue(sectionA, attr("collapsible"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(1)),
				},
			},
			{
				// Deleted outside Terraform: recreated (appended again).
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteSection(ctx, env.Client, pageID, idA)
				}),
				Config: sectionsConfig(name, slug, `  title = "Core services"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(sectionB, plancheck.ResourceActionNoop),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(1)),
				},
			},
		},
	})
}

// Sections of a page deleted outside Terraform disappear with it.
func TestStatusPageSectionResource_pageDeletedOutsideTerraform(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string
	config := sectionsConfig(name, slug, `  title = "Core"`, `  title = "Edge"`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config, Check: captureID(pageRes, &pageID)},
			{
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteStatusPage(ctx, env.Client, pageID)
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(sectionB, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

// Moving a section to another page recreates it there.
func TestStatusPageSectionResource_movePageRequiresReplace(t *testing.T) {
	skipPaidInRealMode(t) // two pages
	env := newEnv(t)
	slugA, slugB := slugName("sp"), slugName("sp")
	config := func(page string) string {
		return fmt.Sprintf(`
resource "mihari_status_page" "one" {
  name = "One"
  slug = %q
}

resource "mihari_status_page" "two" {
  name = "Two"
  slug = %q
}

resource "mihari_status_page_section" "a" {
  status_page_id = mihari_status_page.%s.id
  title          = "Core"
}
`, slugA, slugB, page)
	}
	differentID := statecheck.CompareValue(compare.ValuesDiffer())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:            config("one"),
				ConfigStateChecks: []statecheck.StateCheck{differentID.AddStateValue(sectionA, attr("id"))},
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(sectionA, attr("id")),
					statecheck.CompareValuePairs(sectionA, attr("status_page_id"), "mihari_status_page.two", attr("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

func TestStatusPageSectionResource_validation(t *testing.T) {
	env := newEnv(t)
	section := func(body string) string {
		return fmt.Sprintf(`
resource "mihari_status_page_section" "a" {
  status_page_id = "00000000-0000-4000-8000-000000000001"
%s
}
`, body)
	}
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{Config: section(`  title = ""`), PlanOnly: true, ExpectError: expectError(`UTF-8 character count must be between 1 and 255`)},
			{Config: section(`  title = "Core "`), PlanOnly: true, ExpectError: expectError(`Surrounding whitespace`)},
			{Config: section("  title = \"Core\"\n  position = -1"), PlanOnly: true, ExpectError: expectError(`value must be between 0 and 2147483647`)},
			{
				Config: `
resource "mihari_status_page_section" "a" {
  status_page_id = "page"
  title          = "Core"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be a UUID`),
			},
			{
				// Unknown page: the API answers 404.
				Config:      section(`  title = "Core"`),
				ExpectError: expectError(`Unable to create status page section[\s\S]*HTTP 404`),
			},
		},
	})
}
