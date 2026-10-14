package statuspage_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// namedObjects is a page, a section and a component named pageName, title,
// component and display.
func namedObjects(slug, pageName, title, component, display string) string {
	return pageConfig(pageName, slug, "") + fmt.Sprintf(`
resource "mihari_status_page_section" "a" {
  status_page_id = mihari_status_page.test.id
  title          = %q
}

resource "mihari_status_page_component" "test" {
  status_page_id = mihari_status_page.test.id
  section_id     = mihari_status_page_section.a.id
  name           = %q
  display_name   = %q
}
`, title, component, display)
}

// The API limits names and titles to 255 characters, not bytes: 140 accented
// characters (about 280 bytes) are valid, 256 characters are not.
func TestStatusPage_nameLengthInCharacters(t *testing.T) {
	env := newEnv(t)
	slug := slugName("sp")
	page, title := acctest.AccentedName("page", 140), acctest.AccentedName("sec", 140)
	component, display := acctest.AccentedName("comp", 140), acctest.AccentedName("disp", 140)
	tooLong := acctest.AccentedName("long", 256)
	tooLongErr := expectError(`UTF-8 character count must be between 1 and 255, got: 256`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: namedObjects(slug, tooLong, title, component, display), PlanOnly: true, ExpectError: tooLongErr},
			{Config: namedObjects(slug, page, tooLong, component, display), PlanOnly: true, ExpectError: tooLongErr},
			{Config: namedObjects(slug, page, title, tooLong, display), PlanOnly: true, ExpectError: tooLongErr},
			{Config: namedObjects(slug, page, title, component, tooLong), PlanOnly: true, ExpectError: tooLongErr},
			{
				Config: namedObjects(slug, page, title, component, display),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("name"), knownvalue.StringExact(page)),
					statecheck.ExpectKnownValue(sectionA, attr("title"), knownvalue.StringExact(title)),
					statecheck.ExpectKnownValue(componentRes, attr("name"), knownvalue.StringExact(component)),
					statecheck.ExpectKnownValue(componentRes, attr("display_name"), knownvalue.StringExact(display)),
				},
			},
		},
	})
}
