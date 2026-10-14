package statuspage_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
)

// Attributes left to the web UI when unset (component status and position,
// section position, page locales and default_locale) may change between a
// saved plan and its apply — an operator flags an outage while a rename waits
// in a pipeline. The apply must accept the value the API answers.

func TestStatusPageComponentResource_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID, componentID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: componentConfig(name, slug, `  name = "API"`),
				Check:  resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), captureID(componentRes, &componentID)),
			},
			{
				Config: componentConfig(name, slug, `  name = "API v2"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(componentRes, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("flagging an outage", func(ctx context.Context) error {
						_, err := statuspage.UpdateComponent(ctx, env.Client, pageID, componentID, statuspage.ComponentRequest{
							Status:   client.Value("major_outage"),
							Position: client.Value(int64(7)),
						})
						return err
					}),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(componentRes, attr("name"), knownvalue.StringExact("API v2")),
					statecheck.ExpectKnownValue(componentRes, attr("status"), knownvalue.StringExact("major_outage")),
					statecheck.ExpectKnownValue(componentRes, attr("position"), knownvalue.Int64Exact(7)),
				},
			},
			{
				// Unmanaged values never show up as drift.
				Config: componentConfig(name, slug, `  name = "API v2"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

func TestStatusPageSectionResource_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID, sectionID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: sectionsConfig(name, slug, `  title = "Core"`, `  title = "Edge"`),
				Check:  resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), captureID(sectionA, &sectionID)),
			},
			{
				Config: sectionsConfig(name, slug, `  title = "Core services"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sectionA, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("reordering the section", func(ctx context.Context) error {
						_, err := statuspage.UpdateSection(ctx, env.Client, pageID, sectionID, statuspage.SectionRequest{
							Position: client.Value(int64(9)),
						})
						return err
					}),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sectionA, attr("title"), knownvalue.StringExact("Core services")),
					statecheck.ExpectKnownValue(sectionA, attr("position"), knownvalue.Int64Exact(9)),
				},
			},
			{
				Config: sectionsConfig(name, slug, `  title = "Core services"`, `  title = "Edge"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

func TestStatusPageResource_translationsEditedBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: pageConfig(name, slug, ""), Check: captureID(pageRes, &pageID)},
			{
				Config: pageConfig(name+" renamed", slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("adding a translation", func(ctx context.Context) error {
						_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
							Locales:       client.Value([]string{"en", "fr"}),
							DefaultLocale: client.Value("fr"),
						})
						return err
					}),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("name"), knownvalue.StringExact(name+" renamed")),
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("fr")),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("en"), knownvalue.StringExact("fr"),
					})),
				},
			},
			{
				Config: pageConfig(name+" renamed", slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}
