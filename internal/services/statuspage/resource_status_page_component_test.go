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
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
)

const componentRes = "mihari_status_page_component.test"

// componentConfig is a page with two sections and one component.
func componentConfig(name, slug, body string) string {
	return sectionsConfig(name, slug, `  title = "Core"`, `  title = "Edge"`) + fmt.Sprintf(`
resource "mihari_status_page_component" "test" {
  status_page_id = mihari_status_page.test.id
%s
}
`, body)
}

func TestStatusPageComponentResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	full := componentConfig(name, slug, `
  name         = "API v2"
  section_id   = mihari_status_page_section.a.id
  display_name = "Public API"
  description  = "REST and webhooks"
  visible      = false
  position     = 3
  status       = "degraded"
`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: componentConfig(name, slug, `  name = "API"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionCreate),
					plancheck.ExpectKnownValue(componentRes, attr("visible"), knownvalue.Bool(true)),
					plancheck.ExpectUnknownValue(componentRes, attr("status")),
					plancheck.ExpectUnknownValue(componentRes, attr("position")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("name"), knownvalue.StringExact("API")),
					statecheck.ExpectKnownValue(componentRes, attr("section_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("display_name"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("visible"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(componentRes, attr("position"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("operational")),
					statecheck.ExpectKnownValue(componentRes, attr("monitor_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("heartbeat_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("created_at"), knownvalue.NotNull()),
				},
			},
			{
				ResourceName:      componentRes,
				ImportState:       true,
				ImportStateIdFunc: childImportID(componentRes),
				ImportStateVerify: true,
			},
			{
				ResourceName:  componentRes,
				ImportState:   true,
				ImportStateId: "00000000-0000-4000-8000-000000000001",
				ExpectError:   expectError(`<status_page_id>/<component_id>`),
			},
			{
				Config: full,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("name"), knownvalue.StringExact("API v2")),
					statecheck.CompareValuePairs(componentRes, attr("section_id"), sectionA, attr("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(componentRes, attr("display_name"), knownvalue.StringExact("Public API")),
					statecheck.ExpectKnownValue(componentRes, attr("description"), knownvalue.StringExact("REST and webhooks")),
					statecheck.ExpectKnownValue(componentRes, attr("visible"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(componentRes, attr("position"), knownvalue.Int64Exact(3)),
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("degraded")),
				},
			},
			{
				ResourceName:      componentRes,
				ImportState:       true,
				ImportStateIdFunc: childImportID(componentRes),
				ImportStateVerify: true,
			},
			{
				// Moving to another section is an in-place update.
				Config: componentConfig(name, slug, `
  name         = "API v2"
  section_id   = mihari_status_page_section.b.id
  display_name = "Public API"
  description  = "REST and webhooks"
  visible      = false
  position     = 3
  status       = "degraded"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.CompareValuePairs(componentRes, attr("section_id"), sectionB, attr("id"), compare.ValuesSame()),
				},
			},
			{
				// Clearing the optional attributes: nullable ones are cleared,
				// visible returns to its default, the unmanaged position and
				// status keep their current values.
				Config: componentConfig(name, slug, `  name = "API v2"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(componentRes, attr("section_id"), knownvalue.Null()),
					plancheck.ExpectKnownValue(componentRes, attr("visible"), knownvalue.Bool(true)),
					// Left to the web UI: not predicted by an update, kept by the apply.
					plancheck.ExpectUnknownValue(componentRes, attr("position")),
					plancheck.ExpectUnknownValue(componentRes, attr("status")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("section_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("display_name"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("visible"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(componentRes, attr("position"), knownvalue.Int64Exact(3)),
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("degraded")),
				},
			},
			{ResourceName: componentRes, ImportState: true, ImportStateIdFunc: childImportID(componentRes), ImportStateVerify: true},
		},
	})
}

// status is operational state: unmanaged it follows the web UI, managed it
// is enforced.
func TestStatusPageComponentResource_statusOwnership(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID, componentID string
	setStatusInUI := func(status string) func() {
		return outOfBand(t, func(ctx context.Context) error {
			_, err := statuspage.UpdateComponent(ctx, env.Client, pageID, componentID, statuspage.ComponentRequest{
				Status: client.Value(status),
			})
			return err
		})
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: componentConfig(name, slug, `  name = "API"`),
				Check:  resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), captureID(componentRes, &componentID)),
			},
			{
				PreConfig: setStatusInUI("major_outage"),
				Config:    componentConfig(name, slug, `  name = "API"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("major_outage")),
				},
			},
			{
				// Updating another attribute does not send the status.
				Config: componentConfig(name, slug, "  name = \"API\"\n  description = \"Public REST API\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue(componentRes, attr("status")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("major_outage")),
				},
			},
			{
				Config: componentConfig(name, slug, "  name = \"API\"\n  status = \"maintenance\""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("maintenance")),
				},
			},
			{
				PreConfig: setStatusInUI("operational"),
				Config:    componentConfig(name, slug, "  name = \"API\"\n  status = \"maintenance\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("maintenance")),
				}},
			},
		},
	})
}

// Drift from the structure of the page: section deleted, page deleted,
// component deleted.
func TestStatusPageComponentResource_outOfBandDeletes(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID, sectionID, componentID string
	config := componentConfig(name, slug, `
  name       = "API"
  section_id = mihari_status_page_section.a.id
`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					captureID(pageRes, &pageID), captureID(sectionA, &sectionID), captureID(componentRes, &componentID),
				),
			},
			{
				// Deleting the section un-sections the component.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteSection(ctx, env.Client, pageID, sectionID)
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue(componentRes, attr("section_id")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(componentRes, attr("section_id"), sectionA, attr("id"), compare.ValuesSame()),
				},
			},
			{
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteComponent(ctx, env.Client, pageID, componentID)
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionCreate),
				}},
			},
			{
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteStatusPage(ctx, env.Client, pageID)
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

// UUIDs are case-insensitive: an upper-case reference does not diff against
// the lower-case ID the API answers.
func TestStatusPageComponentResource_upperCaseReferences(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	config := componentConfig(name, slug, `
  name       = "API"
  section_id = upper(mihari_status_page_section.a.id)
`)
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(componentRes, attr("section_id"), knownvalue.StringRegexp(regexp.MustCompile(`^[0-9A-F-]{36}$`))),
				},
			},
			{Config: config, PlanOnly: true},
		},
	})
}

// A component shows the live state of a monitor or a heartbeat of the
// organization. The uptime domain owns those objects; the fake seeds one of
// each (the real-API version of this test lives with the integration tests).
func TestStatusPageComponentResource_sources(t *testing.T) {
	skipInRealMode(t, "relies on the fake's seeded monitor and heartbeat")
	env := newEnv(t, withFakeSources)
	name, slug := acctest.RandomName("page"), slugName("sp")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	var pageID, componentID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: componentConfig(name, slug, "  name = \"API\"\n  monitor_id = \""+fakeMonitorID+"\""),
				Check:  resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), captureID(componentRes, &componentID)),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("monitor_id"), knownvalue.StringExact(fakeMonitorID)),
					statecheck.ExpectKnownValue(componentRes, attr("heartbeat_id"), knownvalue.Null()),
				},
			},
			{ResourceName: componentRes, ImportState: true, ImportStateIdFunc: childImportID(componentRes), ImportStateVerify: true},
			{
				Config: componentConfig(name, slug, "  name = \"API\"\n  heartbeat_id = \""+fakeHeartbeatID+"\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("monitor_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("heartbeat_id"), knownvalue.StringExact(fakeHeartbeatID)),
				},
			},
			{
				// Unlinking: the component becomes a manual one.
				Config: componentConfig(name, slug, `  name = "API"`),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(componentRes, attr("id")),
					statecheck.ExpectKnownValue(componentRes, attr("monitor_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(componentRes, attr("heartbeat_id"), knownvalue.Null()),
				},
				Check: func(*terraform.State) error {
					c, err := statuspage.GetComponent(context.Background(), env.Client, pageID, componentID)
					if err != nil {
						return err
					}
					if c.Source != nil {
						return fmt.Errorf("API source = %+v, want null", *c.Source)
					}
					return nil
				},
			},
			{
				// The platform refuses a monitor that is not the organization's.
				Config:      componentConfig(name, slug, "  name = \"API\"\n  monitor_id = \"00000000-0000-4000-b000-00000000ffff\""),
				ExpectError: expectError(`HTTP 400[\s\S]*source.id: unknown monitor`),
			},
		},
	})
}

func TestStatusPageComponentResource_validation(t *testing.T) {
	env := newEnv(t)
	component := func(body string) string {
		return fmt.Sprintf(`
resource "mihari_status_page_component" "test" {
  status_page_id = "00000000-0000-4000-8000-000000000001"
%s
}
`, body)
	}
	invalid := func(body, pattern string) resource.TestStep {
		return resource.TestStep{Config: component(body), PlanOnly: true, ExpectError: expectError(pattern)}
	}
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			invalid(`
  name         = "API"
  monitor_id   = "00000000-0000-4000-8000-00000000000a"
  heartbeat_id = "00000000-0000-4000-8000-00000000000b"
`, `Invalid Attribute Combination`),
			invalid("  name = \"API\"\n  status = \"down\"", `value must be one of`),
			invalid("  name = \"API\"\n  section_id = \"core\"", `must be a UUID`),
			invalid("  name = \"API\"\n  monitor_id = \"api\"", `must be a UUID`),
			invalid("  name = \"API\"\n  position = -1", `value must be between 0`),
			invalid("  name = \"API\"\n  description = \"\"", `string length must be at least 1`),
			invalid("  name = \"API\"\n  display_name = \"\"", `UTF-8 character count must be between 1 and 255`),
			invalid(`  name = " API"`, `Surrounding whitespace`),
		},
	})
}

// A section of another page is refused by the API (400).
func TestStatusPageComponentResource_sectionOfAnotherPage(t *testing.T) {
	skipPaidInRealMode(t) // two pages
	env := newEnv(t)
	slugA, slugB := slugName("sp"), slugName("sp")
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "mihari_status_page" "one" {
  name = "One"
  slug = %q
}

resource "mihari_status_page" "two" {
  name = "Two"
  slug = %q
}

resource "mihari_status_page_section" "other" {
  status_page_id = mihari_status_page.two.id
  title          = "Elsewhere"
}

resource "mihari_status_page_component" "test" {
  status_page_id = mihari_status_page.one.id
  section_id     = mihari_status_page_section.other.id
  name           = "API"
}
`, slugA, slugB),
			ExpectError: expectError(`HTTP 400[\s\S]*sectionId: unknown section`),
		}},
	})
}
