package telemetry_test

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
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const sourceAddr = "mihari_telemetry_source.test"

func sourceConfig(name, body string) string {
	return fmt.Sprintf(`
resource "mihari_telemetry_source" "test" {
  name = %q
%s
}
`, name, body)
}

func attr(name string) tfjsonpath.Path { return tfjsonpath.New(name) }

func setOf(values ...string) []knownvalue.Check {
	out := make([]knownvalue.Check, 0, len(values))
	for _, v := range values {
		out = append(out, knownvalue.StringExact(v))
	}
	return out
}

func TestTelemetrySource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("src")
	sameID := statecheck.CompareValue(compare.ValuesSame())
	sameSlug := statecheck.CompareValue(compare.ValuesSame())
	sameToken := statecheck.CompareValue(compare.ValuesSame())
	samePublicKey := statecheck.CompareValue(compare.ValuesSame())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{
				// Minimal configuration: every server default lands in state.
				Config: sourceConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionCreate),
						plancheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs"))),
						plancheck.ExpectUnknownValue(sourceAddr, attr("ingest_token")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("production")),
					statecheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(sourceAddr, attr("token_rotation"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("slug"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					statecheck.ExpectKnownValue(sourceAddr, attr("token_prefix"), knownvalue.StringRegexp(prefixRE)),
					statecheck.ExpectKnownValue(sourceAddr, attr("public_key"), knownvalue.StringRegexp(publicKeyRE)),
					statecheck.ExpectKnownValue(sourceAddr, attr("created_at"), knownvalue.NotNull()),
					statecheck.ExpectSensitiveValue(sourceAddr, attr("ingest_token")),
					statecheck.ExpectSensitiveValue(sourceAddr, attr("public_key")),
					sameID.AddStateValue(sourceAddr, attr("id")),
					sameSlug.AddStateValue(sourceAddr, attr("slug")),
					sameToken.AddStateValue(sourceAddr, attr("ingest_token")),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
				},
			},
			{
				// The token cannot be read back: import leaves it null.
				ResourceName:            sourceAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ingest_token", "token_rotation"},
				ImportStateCheck:        importedWithoutToken,
			},
			{
				// Every argument changes in place; the token and slug stay.
				Config: sourceConfig(name+"-renamed", `
  description = "API pods"
  environment = "staging"
  signals     = ["traces", "logs", "metrics"]
  paused      = true
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(sourceAddr, attr("protocols")),
						plancheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
						plancheck.ExpectKnownValue(sourceAddr, attr("slug"), knownvalue.StringExact(name)),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.StringExact("API pods")),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("staging")),
					statecheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs", "metrics", "traces"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector", "prometheus"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(true)),
					sameID.AddStateValue(sourceAddr, attr("id")),
					sameSlug.AddStateValue(sourceAddr, attr("slug")),
					sameToken.AddStateValue(sourceAddr, attr("ingest_token")),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
				},
			},
			{
				// Clearing the plain Optional description sends null; unset
				// Optional+Computed arguments keep their current value.
				Config: sourceConfig(name+"-renamed", `
  signals = ["metrics"]
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.Null()),
						// Left to the web app: not predicted by an update, kept by the apply.
						plancheck.ExpectUnknownValue(sourceAddr, attr("environment")),
						plancheck.ExpectUnknownValue(sourceAddr, attr("paused")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("staging")),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "prometheus"))),
					sameID.AddStateValue(sourceAddr, attr("id")),
					sameToken.AddStateValue(sourceAddr, attr("ingest_token")),
				},
			},
			{
				// Removing signals falls back to the documented default.
				Config: sourceConfig(name+"-renamed", `
  paused = false
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs"))),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(false)),
					sameID.AddStateValue(sourceAddr, attr("id")),
					sameToken.AddStateValue(sourceAddr, attr("ingest_token")),
				},
			},
		},
	})
}

func TestTelemetrySource_tokenRotation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("rot")
	var id string
	rotated := statecheck.CompareValue(compare.ValuesDiffer())
	stable := statecheck.CompareValue(compare.ValuesSame())
	samePublicKey := statecheck.CompareValue(compare.ValuesSame())
	sameID := statecheck.CompareValue(compare.ValuesSame())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{
				// token_rotation is ignored on creation: a new source already
				// has a fresh token.
				Config: sourceConfig(name, `  token_rotation = "1"`),
				Check: resource.ComposeTestCheckFunc(
					captureID(sourceAddr, &id),
					expectRotations(env, sourcesPath, &id, 0),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("token_rotation"), knownvalue.StringExact("1")),
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					rotated.AddStateValue(sourceAddr, attr("ingest_token")),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
					sameID.AddStateValue(sourceAddr, attr("id")),
				},
			},
			{
				// Changing the marker rotates in place, never replaces.
				Config: sourceConfig(name, `  token_rotation = "2"`),
				Check:  expectRotations(env, sourcesPath, &id, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(sourceAddr, attr("ingest_token")),
						plancheck.ExpectUnknownValue(sourceAddr, attr("token_prefix")),
						plancheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					rotated.AddStateValue(sourceAddr, attr("ingest_token")),
					stable.AddStateValue(sourceAddr, attr("ingest_token")),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
					sameID.AddStateValue(sourceAddr, attr("id")),
				},
			},
			{
				// Removing the marker does not rotate.
				Config: sourceConfig(name, ""),
				Check:  expectRotations(env, sourcesPath, &id, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("token_rotation"), knownvalue.Null()),
					stable.AddStateValue(sourceAddr, attr("ingest_token")),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
				},
			},
			{
				// A rotation made outside Terraform invalidates the stored
				// token: refresh nulls it instead of keeping a dead secret.
				PreConfig: rotateOutOfBand(t, env, sourcesPath, &id),
				Config:    sourceConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("token_prefix"), knownvalue.StringRegexp(prefixRE)),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
				},
			},
			{
				// Setting the marker again mints a token into the state (the
				// out-of-band rotation was the second call).
				Config: sourceConfig(name, `  token_rotation = "after-out-of-band"`),
				Check:  expectRotations(env, sourcesPath, &id, 3),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(sourceAddr, attr("ingest_token")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					samePublicKey.AddStateValue(sourceAddr, attr("public_key")),
					sameID.AddStateValue(sourceAddr, attr("id")),
				},
			},
		},
	})
}

func TestTelemetrySource_importThenRotate(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("imp")
	var id string

	env.Test(resource.TestCase{
		// `removed` blocks need Terraform 1.7.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_7_0)},
		CheckDestroy:           checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{
				Config: sourceConfig(name, `  signals = ["traces"]`),
				Check:  captureID(sourceAddr, &id),
			},
			{
				// Forget the source without destroying it.
				Config: `
removed {
  from = mihari_telemetry_source.test
  lifecycle {
    destroy = false
  }
}
`,
			},
			{
				// Adopt it again, like an object created in the web app.
				Config:             sourceConfig(name, `  signals = ["traces"]`),
				ResourceName:       sourceAddr,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(_ *terraform.State) (string, error) { return id, nil },
				ImportStateCheck:   importedWithoutToken,
			},
			{
				// Same configuration: the imported state matches it exactly.
				Config: sourceConfig(name, `  signals = ["traces"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp"))),
				},
			},
			{
				// The documented way to get a token after import.
				Config: sourceConfig(name, `
  signals        = ["traces"]
  token_rotation = "after-import"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(sourceAddr, attr("ingest_token")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					statecheck.ExpectKnownValue(sourceAddr, attr("id"), knownvalue.StringFunc(func(v string) error {
						if v != id {
							return fmt.Errorf("expected the imported id %s, got %s", id, v)
						}
						return nil
					})),
				},
			},
		},
	})
}

func TestTelemetrySource_outOfBandDelete(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("oob")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{
				Config: sourceConfig(name, ""),
				Check:  captureID(sourceAddr, &id),
			},
			{
				// Read answers 404 → the resource leaves the state and is recreated.
				PreConfig: deleteOutOfBand(t, env, sourcesPath, &id),
				Config:    sourceConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionCreate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
				},
			},
		},
	})
}

func TestTelemetrySource_importOtherKindIsNotFound(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("kind")
	var appID string
	cfg := sourceConfig(name, "") + fmt.Sprintf(`
resource "mihari_error_application" "app" {
  name     = %q
  platform = "go"
}
`, name+"-app")

	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  captureID("mihari_error_application.app", &appID),
			},
			{
				// An error application ID on the telemetry route is a 404.
				Config:            cfg,
				ResourceName:      sourceAddr,
				ImportState:       true,
				ImportStateIdFunc: func(_ *terraform.State) (string, error) { return appID, nil },
				ExpectError:       regexp.MustCompile(`Cannot import non-existent remote object`),
			},
			{
				// A malformed ID is refused before any API call.
				Config:        cfg,
				ResourceName:  sourceAddr,
				ImportState:   true,
				ImportStateId: "api-logs",
				ExpectError:   wordsRE(`Invalid import ID`),
			},
		},
	})
}

func TestTelemetrySource_outOfBandChanges(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("drift")
	var id string
	patch := func(body map[string]any) func() {
		return func() {
			if err := env.Client.Patch(context.Background(), sourcesPath+id, body, nil); err != nil {
				t.Fatalf("out-of-band PATCH of %s: %v", id, err)
			}
		}
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{
				Config: sourceConfig(name, ""),
				Check:  captureID(sourceAddr, &id),
			},
			{
				// Unset Optional+Computed arguments are not managed: pausing the
				// source or relabelling it in the web app is not drift.
				PreConfig: patch(map[string]any{"paused": true, "environment": "development"}),
				Config:    sourceConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("development")),
				},
			},
			{
				// Managed arguments changed elsewhere are restored in place.
				PreConfig: patch(map[string]any{"name": name + "-ui", "description": "set in the UI", "signals": []string{"metrics"}}),
				Config:    sourceConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(sourceAddr, attr("name"), knownvalue.StringExact(name)),
						plancheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.Null()),
						plancheck.ExpectKnownValue(sourceAddr, attr("signals"), knownvalue.SetExact(setOf("logs"))),
						plancheck.ExpectUnknownValue(sourceAddr, attr("protocols")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(sourceAddr, attr("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(sourceAddr, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("development")),
				},
			},
		},
	})
}

func TestTelemetrySource_validation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("val")
	cases := []struct {
		body string
		err  string
	}{
		{body: `  signals = []`, err: `signals set must contain at least 1 elements`},
		{body: `  signals = ["errors"]`, err: `value must be one of`},
		{body: `  signals = ["logs", "spans"]`, err: `value must be one of`},
		{body: `  description = ""`, err: `must not be empty and must not start or end with whitespace`},
		{body: `  description = "trailing "`, err: `must not be empty and must not start or end with whitespace`},
		{body: `  environment = " staging"`, err: `must not be empty and must not start or end with whitespace`},
	}
	steps := make([]resource.TestStep, 0, len(cases)+2)
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      sourceConfig(name, c.body),
			ExpectError: wordsRE(c.err),
		})
	}
	steps = append(steps,
		resource.TestStep{
			Config:      sourceConfig("", ""),
			ExpectError: wordsRE(`UTF-8 character count must be between 1 and 255`),
		},
		resource.TestStep{
			Config:      sourceConfig(" "+name, ""),
			ExpectError: wordsRE(`must not be empty and must not start or end with whitespace`),
		},
	)
	env.Test(resource.TestCase{Steps: steps})
}
