package statuspage_test

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// upperImportID is childImportID in upper case: the API accepts UUIDs in any
// case and the import ID may be pasted from anywhere.
func upperImportID(addr string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		id, err := childImportID(addr)(s)
		return strings.ToUpper(id), err
	}
}

// A section or component imported with an upper-case
// "<status_page_id>/<child_id>" must match the configuration, which
// references mihari_status_page.<name>.id (lower case): no replacement.
func TestStatusPageChildren_importUpperCaseID(t *testing.T) {
	env := newEnv(t)
	if env.Fake != nil {
		env.Fake.Do(env.Fake.UseLetterIDs) // real platform IDs are random hex
	}
	name, slug := acctest.RandomName("page"), slugName("sp")

	steps := []resource.TestStep{{Config: componentConfig(name, slug, `  name = "API"`)}}
	for _, addr := range []string{sectionA, componentRes} {
		steps = append(steps,
			resource.TestStep{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateIdFunc: upperImportID(addr),
				ImportStateVerify: true,
			},
			resource.TestStep{
				// An import block: the plan must be a no-op import, not a
				// destroy and recreate of the imported object.
				ResourceName:      addr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: upperImportID(addr),
				ImportPlanChecks: resource.ImportPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop),
				}},
			},
		)
	}
	env.Test(resource.TestCase{CheckDestroy: checkDestroyed(env), Steps: steps})
}
