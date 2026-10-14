package notification_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// The API limits a channel name to 255 characters, not bytes: a name of 140
// accented characters (about 280 bytes) is valid, 256 characters are not.
func TestNotificationChannelResource_nameLengthInCharacters(t *testing.T) {
	env := newEnv(t)
	name := acctest.AccentedName("chan", 140)
	email := acctest.RandomName("chan") + "@example.com"

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      emailConfig(acctest.AccentedName("chan", 256), email),
				PlanOnly:    true,
				ExpectError: expectWords(`UTF-8 character count must be between 1 and 255, got: 256`),
			},
			{
				Config: emailConfig(name, email),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, attr("name"), knownvalue.StringExact(name)),
				},
			},
		},
	})
}

// expectWords matches words across Terraform's line wrapping of diagnostics.
func expectWords(words string) *regexp.Regexp {
	parts := strings.Fields(words)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile(strings.Join(parts, `\s+`))
}
