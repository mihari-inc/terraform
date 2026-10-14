package oncall_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	resourceExample   = "../../../examples/resources/mihari_on_call_schedule/resource.tf"
	dataSourceExample = "../../../examples/data-sources/mihari_on_call_schedule/data-source.tf"
	exampleScheduleID = `"5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01"`
)

func readExample(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	return string(raw)
}

// The registry examples must apply cleanly: they are documentation users
// copy. Only the example emails and the example ID are swapped for objects
// of the fake organization.
func TestExamples(t *testing.T) {
	if acctest.RealMode() {
		t.Skip("the examples use fixed names, emails and IDs; checked against the fake only")
	}
	env := acctest.New(t, domain())
	resources := strings.NewReplacer(
		"ana@example.com", acctest.FakeOwnerEmail,
		"bob@example.com", acctest.FakeResponderEmail,
	).Replace(readExample(t, resourceExample))
	dataSources := strings.NewReplacer(
		`"Primary"`, `"Payments primary"`,
		exampleScheduleID, "mihari_on_call_schedule.infrastructure.id",
	).Replace(readExample(t, dataSourceExample))

	weekly := "mihari_on_call_schedule.payments_primary"
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: resources,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(weekly, tfjsonpath.New("handoff_time"), knownvalue.StringExact("09:00")),
					statecheck.ExpectKnownValue("mihari_on_call_schedule.support", tfjsonpath.New("shift_minutes"), knownvalue.Int64Exact(1440)),
					statecheck.ExpectKnownValue("mihari_on_call_schedule.support", tfjsonpath.New("handoff_time"), knownvalue.StringExact("08:00")),
					statecheck.ExpectKnownValue("mihari_on_call_schedule.infrastructure", tfjsonpath.New("participant_names"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("Olivia Owner"), knownvalue.StringExact("Rémi Responder"), knownvalue.StringExact("Olivia Owner"),
					})),
				},
			},
			{
				Config: resources + "\n" + dataSources,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(weekly, tfjsonpath.New("id"),
						"data.mihari_on_call_schedule.primary", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownOutputValue("primary_on_call_now", knownvalue.ObjectPartial(map[string]knownvalue.Check{
						"user_id": knownvalue.NotNull(),
						"until":   knownvalue.NotNull(),
					})),
				},
			},
			{
				// The data source example as published: schema-valid, it only
				// fails because the example objects do not exist in the fake.
				Config:      readExample(t, dataSourceExample),
				ExpectError: expectError(`On-call schedule not found`),
			},
		},
	})
}
