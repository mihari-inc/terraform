package telemetry_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry"
)

// `paused` and `environment` are left to the web app when unset: an operator
// may pause ingestion or relabel the environment between a saved plan and its
// apply. The apply must accept what the API answers.

func TestTelemetrySource_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("src")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
		Steps: []resource.TestStep{
			{Config: sourceConfig(name, ""), Check: captureID(sourceAddr, &id)},
			{
				Config: sourceConfig(name+"-v2", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(sourceAddr, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("pausing the source", editInWebApp(env, telemetry.KindTelemetry, &id)),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(sourceAddr, attr("name"), knownvalue.StringExact(name+"-v2")),
					statecheck.ExpectKnownValue(sourceAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(sourceAddr, attr("environment"), knownvalue.StringExact("staging")),
				},
			},
			{
				Config: sourceConfig(name+"-v2", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

func TestErrorApplication_uiEditBetweenPlanAndApply(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("app")
	var id string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env, "mihari_error_application", appsPath),
		Steps: []resource.TestStep{
			{Config: appConfig(name, "node", ""), Check: captureID(appAddr, &id)},
			{
				Config: appConfig(name+"-v2", "node", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(appAddr, plancheck.ResourceActionUpdate),
					acctest.BetweenPlanAndApply("pausing the application", editInWebApp(env, telemetry.KindErrorApp, &id)),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(appAddr, attr("name"), knownvalue.StringExact(name+"-v2")),
					statecheck.ExpectKnownValue(appAddr, attr("paused"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(appAddr, attr("environment"), knownvalue.StringExact("staging")),
				},
			},
			{
				Config: appConfig(name+"-v2", "node", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

// editInWebApp pauses the object and relabels its environment, as the web
// app would.
func editInWebApp(env *acctest.Env, kind telemetry.Kind, id *string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		_, err := telemetry.UpdateSource(ctx, env.Client, kind, *id, telemetry.SourceRequest{
			Paused:      client.Value(true),
			Environment: client.Value("staging"),
		})
		return err
	}
}
