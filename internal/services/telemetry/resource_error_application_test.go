package telemetry_test

import (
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
)

const appAddr = "mihari_error_application.test"

func appConfig(name, platform, body string) string {
	return fmt.Sprintf(`
resource "mihari_error_application" "test" {
  name     = %q
  platform = %q
%s
}
`, name, platform, body)
}

func TestErrorApplication_lifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("app")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	sameDSN := statecheck.CompareValue(compare.ValuesSame())
	samePublicKey := statecheck.CompareValue(compare.ValuesSame())
	sameToken := statecheck.CompareValue(compare.ValuesSame())
	rotated := statecheck.CompareValue(compare.ValuesDiffer())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_error_application", appsPath),
		Steps: []resource.TestStep{
			{
				Config: appConfig(name, "node", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAddr, plancheck.ResourceActionCreate),
						plancheck.ExpectUnknownValue(appAddr, attr("dsn")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(appAddr, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(appAddr, attr("platform"), knownvalue.StringExact("node")),
					statecheck.ExpectKnownValue(appAddr, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(appAddr, attr("environment"), knownvalue.StringExact("production")),
					statecheck.ExpectKnownValue(appAddr, attr("paused"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(appAddr, attr("slug"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(appAddr, attr("dsn"), knownvalue.StringRegexp(dsnRE)),
					statecheck.ExpectKnownValue(appAddr, attr("public_key"), knownvalue.StringRegexp(publicKeyRE)),
					statecheck.ExpectKnownValue(appAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					statecheck.ExpectKnownValue(appAddr, attr("token_prefix"), knownvalue.StringRegexp(prefixRE)),
					statecheck.ExpectKnownValue(appAddr, attr("created_at"), knownvalue.NotNull()),
					statecheck.ExpectSensitiveValue(appAddr, attr("dsn")),
					statecheck.ExpectSensitiveValue(appAddr, attr("public_key")),
					statecheck.ExpectSensitiveValue(appAddr, attr("ingest_token")),
					sameID.AddStateValue(appAddr, attr("id")),
					sameDSN.AddStateValue(appAddr, attr("dsn")),
					samePublicKey.AddStateValue(appAddr, attr("public_key")),
					sameToken.AddStateValue(appAddr, attr("ingest_token")),
				},
			},
			{
				ResourceName:            appAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ingest_token", "token_rotation"},
				ImportStateCheck:        importedWithoutToken,
			},
			{
				// Every argument, platform included, changes in place.
				Config: appConfig(name+"-renamed", "python", `
  description = "Checkout backend"
  environment = "staging"
  paused      = true
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(appAddr, attr("dsn"), knownvalue.StringRegexp(dsnRE)),
						plancheck.ExpectKnownValue(appAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(appAddr, attr("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(appAddr, attr("platform"), knownvalue.StringExact("python")),
					statecheck.ExpectKnownValue(appAddr, attr("description"), knownvalue.StringExact("Checkout backend")),
					statecheck.ExpectKnownValue(appAddr, attr("environment"), knownvalue.StringExact("staging")),
					statecheck.ExpectKnownValue(appAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(appAddr, attr("slug"), knownvalue.StringExact(name)),
					sameID.AddStateValue(appAddr, attr("id")),
					sameDSN.AddStateValue(appAddr, attr("dsn")),
					sameToken.AddStateValue(appAddr, attr("ingest_token")),
					rotated.AddStateValue(appAddr, attr("ingest_token")),
				},
			},
			{
				// Clear the description and rotate: the DSN survives the rotation.
				Config: appConfig(name+"-renamed", "python", `
  token_rotation = "2026-10"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(appAddr, attr("description"), knownvalue.Null()),
						plancheck.ExpectUnknownValue(appAddr, attr("ingest_token")),
						plancheck.ExpectUnknownValue(appAddr, attr("token_prefix")),
						plancheck.ExpectKnownValue(appAddr, attr("dsn"), knownvalue.StringRegexp(dsnRE)),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(appAddr, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(appAddr, attr("environment"), knownvalue.StringExact("staging")),
					statecheck.ExpectKnownValue(appAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(appAddr, attr("token_rotation"), knownvalue.StringExact("2026-10")),
					statecheck.ExpectKnownValue(appAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					sameID.AddStateValue(appAddr, attr("id")),
					sameDSN.AddStateValue(appAddr, attr("dsn")),
					samePublicKey.AddStateValue(appAddr, attr("public_key")),
					rotated.AddStateValue(appAddr, attr("ingest_token")),
				},
			},
		},
	})
}

func TestErrorApplication_outOfBandDelete(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("appoob")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_error_application", appsPath),
		Steps: []resource.TestStep{
			{
				Config: appConfig(name, "browser", ""),
				Check:  captureID(appAddr, &id),
			},
			{
				PreConfig: deleteOutOfBand(t, env, appsPath, &id),
				Config:    appConfig(name, "browser", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAddr, plancheck.ResourceActionCreate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(appAddr, attr("dsn"), knownvalue.StringRegexp(dsnRE)),
				},
			},
		},
	})
}

func TestErrorApplication_importOtherKindIsNotFound(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("appkind")
	var sourceID string
	cfg := appConfig(name, "go", "") + fmt.Sprintf(`
resource "mihari_telemetry_source" "src" {
  name = %q
}
`, name+"-src")

	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  captureID("mihari_telemetry_source.src", &sourceID),
			},
			{
				// A telemetry source ID on the application route is a 404.
				Config:            cfg,
				ResourceName:      appAddr,
				ImportState:       true,
				ImportStateIdFunc: func(_ *terraform.State) (string, error) { return sourceID, nil },
				ExpectError:       regexp.MustCompile(`Cannot import non-existent remote object`),
			},
			{
				// A slug is not an ID: refused before any API call.
				Config:        cfg,
				ResourceName:  appAddr,
				ImportState:   true,
				ImportStateId: name,
				ExpectError:   wordsRE(`Invalid import ID`),
			},
		},
	})
}

func TestErrorApplication_validation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("appval")
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "mihari_error_application" "test" {
  name = %q
}
`, name),
				ExpectError: wordsRE(`The argument "platform" is required`),
			},
			{
				Config:      appConfig(name, "cobol", ""),
				ExpectError: wordsRE(`value must be one of`),
			},
			{
				Config:      appConfig(name+" ", "go", ""),
				ExpectError: wordsRE(`must not be empty and must not start or end with whitespace`),
			},
			{
				Config:      appConfig(name, "go", `  environment = ""`),
				ExpectError: wordsRE(`must not be empty and must not start or end with whitespace`),
			},
			{
				// Signals are fixed to errors for applications.
				Config:      appConfig(name, "go", `  signals = ["errors"]`),
				ExpectError: wordsRE(`An argument named "signals" is not expected here`),
			},
		},
	})
}
