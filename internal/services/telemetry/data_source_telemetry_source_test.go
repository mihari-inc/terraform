package telemetry_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

func TestTelemetrySourceDataSource(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("ds")
	objects := fmt.Sprintf(`
resource "mihari_telemetry_source" "api" {
  name        = %[1]q
  description = "API pods"
  signals     = ["logs", "traces"]
}

# A longer name sharing the prefix must not match an exact lookup.
resource "mihari_telemetry_source" "other" {
  name = "%[1]s-other"
}

# Error applications are not telemetry sources.
resource "mihari_error_application" "app" {
  name     = "%[1]s-app"
  platform = "node"
}
`, name)

	byID := "data.mihari_telemetry_source.by_id"
	byName := "data.mihari_telemetry_source.by_name"
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: objects + `
data "mihari_telemetry_source" "by_id" {
  id = mihari_telemetry_source.api.id
}

data "mihari_telemetry_source" "by_name" {
  name = mihari_telemetry_source.api.name
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(byID, attr("id"), "mihari_telemetry_source.api", attr("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(byName, attr("id"), "mihari_telemetry_source.api", attr("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(byName, attr("public_key"), "mihari_telemetry_source.api", attr("public_key"), compare.ValuesSame()),
					statecheck.CompareValuePairs(byName, attr("token_prefix"), "mihari_telemetry_source.api", attr("token_prefix"), compare.ValuesSame()),
					statecheck.CompareValuePairs(byID, attr("slug"), "mihari_telemetry_source.api", attr("slug"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(byID, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(byID, attr("description"), knownvalue.StringExact("API pods")),
					statecheck.ExpectKnownValue(byID, attr("environment"), knownvalue.StringExact("production")),
					statecheck.ExpectKnownValue(byID, attr("signals"), knownvalue.SetExact(setOf("logs", "traces"))),
					statecheck.ExpectKnownValue(byID, attr("protocols"), knownvalue.SetExact(setOf("otlp", "vector"))),
					statecheck.ExpectKnownValue(byID, attr("paused"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(byID, attr("last_event_at"), knownvalue.Null()),
					statecheck.ExpectKnownValue(byID, attr("created_at"), knownvalue.NotNull()),
					statecheck.ExpectSensitiveValue(byID, attr("public_key")),
				},
			},
			{
				Config:      objects + fmt.Sprintf(`data "mihari_telemetry_source" "x" { name = "%s-missing" }`, name),
				ExpectError: wordsRE(`Telemetry source not found`),
			},
			{
				// An error application is never returned, by name or by id.
				Config:      objects + fmt.Sprintf(`data "mihari_telemetry_source" "x" { name = "%s-app" }`, name),
				ExpectError: wordsRE(`Telemetry source not found`),
			},
			{
				Config:      objects + `data "mihari_telemetry_source" "x" { id = mihari_error_application.app.id }`,
				ExpectError: wordsRE(`Telemetry source not found`),
			},
			{
				// A slug or a name is not an ID: refused at plan time.
				Config:      objects + fmt.Sprintf(`data "mihari_telemetry_source" "x" { id = %q }`, name),
				ExpectError: wordsRE(`must be the ID (a UUID) of a telemetry source`),
			},
			{
				Config:      objects + `data "mihari_telemetry_source" "x" {}`,
				ExpectError: wordsRE(`Exactly one of these attributes must be configured: [id,name]`),
			},
			{
				Config: objects + fmt.Sprintf(`
data "mihari_telemetry_source" "x" {
  id   = mihari_telemetry_source.api.id
  name = %q
}`, name),
				ExpectError: wordsRE(`Invalid Attribute Combination`),
			},
			{
				// End on a valid configuration so the post-test destroy can run.
				Config: objects,
			},
		},
	})
}

func TestTelemetrySourceDataSource_ambiguousName(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("dup")
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "mihari_telemetry_source" "a" { name = %[1]q }
resource "mihari_telemetry_source" "b" { name = %[1]q }
`, name),
			},
			{
				// Names are not unique: an ambiguous lookup fails instead of guessing.
				Config: fmt.Sprintf(`
resource "mihari_telemetry_source" "a" { name = %[1]q }
resource "mihari_telemetry_source" "b" { name = %[1]q }
data "mihari_telemetry_source" "x" { name = %[1]q }
`, name),
				ExpectError: wordsRE(`Several telemetry sources match`),
			},
			{
				// End on a valid configuration so the post-test destroy can run.
				Config: fmt.Sprintf(`
resource "mihari_telemetry_source" "a" { name = %[1]q }
resource "mihari_telemetry_source" "b" { name = %[1]q }
`, name),
			},
		},
	})
}
