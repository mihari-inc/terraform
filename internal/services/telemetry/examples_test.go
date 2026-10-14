package telemetry_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	sourceExample     = "../../../examples/resources/mihari_telemetry_source/resource.tf"
	appExample        = "../../../examples/resources/mihari_error_application/resource.tf"
	dataSourceExample = "../../../examples/data-sources/mihari_telemetry_source/data-source.tf"
)

// The registry examples must apply cleanly: they are documentation users copy.
func TestExamples(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("the examples use fixed names and IDs; checked against the fake only")
	}
	env := newEnv(t)
	env.Test(resource.TestCase{
		CheckDestroy: resource.ComposeTestCheckFunc(
			checkDestroyed(env, "mihari_telemetry_source", sourcesPath),
			checkDestroyed(env, "mihari_error_application", appsPath),
		),
		Steps: []resource.TestStep{
			{
				ConfigFile: config.StaticFile(sourceExample),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("mihari_telemetry_source.api", attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
					statecheck.ExpectKnownValue("mihari_telemetry_source.api", attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					statecheck.ExpectKnownValue("mihari_telemetry_source.cluster_metrics", attr("protocols"), knownvalue.SetExact(setOf("otlp", "prometheus"))),
					statecheck.ExpectKnownValue("mihari_telemetry_source.cluster_metrics", attr("environment"), knownvalue.StringExact("production")),
					statecheck.ExpectSensitiveValue("mihari_telemetry_source.api", attr("ingest_token")),
				},
			},
			{
				ConfigFile: config.StaticFile(appExample),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("mihari_error_application.web", attr("dsn"), knownvalue.StringRegexp(dsnRE)),
					statecheck.ExpectKnownValue("mihari_error_application.checkout", attr("environment"), knownvalue.StringExact("staging")),
					statecheck.ExpectKnownValue("mihari_error_application.checkout", attr("ingest_token"), knownvalue.StringRegexp(tokenRE)),
				},
			},
			{
				// Schema-valid (no "Unsupported argument"): it only fails
				// because the example name and ID do not exist in the fake.
				ConfigFile:  config.StaticFile(dataSourceExample),
				ExpectError: wordsRE(`Telemetry source not found`),
			},
		},
	})
}
