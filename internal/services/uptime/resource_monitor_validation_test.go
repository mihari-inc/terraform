package uptime_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// Configuration errors caught at plan time, before any API call.
func TestMonitorResource_planValidation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")

	cases := []struct {
		config string
		err    string
	}{
		{monitorTyped(name, "smtp", "mail.example.com:25"), `value must be one of`},
		{monitorTyped(name, "tcp", "db.example.com:5432", `method = "GET"`), `method only applies to http monitors`},
		{monitorTyped(name, "dns", "example.com", `keyword = "ok"`), `keyword only applies to http monitors`},
		{monitorTyped(name, "http", "https://example.com", `dns_record_type = "A"`), `dns_record_type only applies to dns monitors`},
		{monitorTyped(name, "ping", "example.com", `request_headers = [{ name = "X", value = "1" }]`), `request_headers only applies to http monitors`},
		{monitorWith(name, `method = "get"`), `value must be one of`},
		{monitorWith(name, `interval_seconds = 10`), `value must be between 30 and 86400, got: 10`},
		{monitorWith(name, `timeout_ms = 500`), `value must be between 1000 and 60000, got: 500`},
		{monitorWith(name, `retries = 11`), `value must be between 0 and 10, got: 11`},
		{monitorWith(name, `degraded_threshold_ms = 50`), `value must be at least 100, got: 50`},
		{monitorWith(name, `expected_status_code = 600`), `value must be between 100 and 599, got: 600`},
		{monitorWith(name, `regions = []`), `set must contain at least 1 elements`},
		{monitorWith(name, `escalation_policy_id = "ABCDEF00-0000-4000-8000-000000000000"`), `must be a lowercase UUID`},
		{monitorWith(name, `data_source_ids = ["not-a-uuid"]`), `must be a lowercase UUID`},
		{monitorWith(name, `github_repo = "not a repo"`), `must be a GitHub repository in the form owner/repo`},
		{monitorWith(name, `team = ""`), `string length must be at least 1`},
		{monitorWith(name, `request_headers = [{ name = "", value = "x" }]`), `string length must be at least 1`},
		{monitorTyped(" "+name, "http", "https://example.com"), `must not start or end with whitespace`},
		{monitorTyped(name, "http", "https://example.com "), `must not start or end with whitespace`},
		{monitorTyped(strings.Repeat("n", 256), "http", "https://example.com"), `UTF-8 character count must be between 1 and 255`},
	}
	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{Config: c.config, PlanOnly: true, ExpectError: expectError(c.err)})
	}
	env.Test(resource.TestCase{Steps: steps})
}

// Settings the API validates: unknown or disabled regions and references are
// rejected with 400, never silently dropped.
func TestMonitorResource_apiValidation(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      monitorWith(name, `regions = ["US-EAST-1"]`),
				ExpectError: expectError(`unknown or disabled region US-EAST-1`),
			},
			{
				Config:      monitorWith(name, `regions = ["EU-WEST-1", "MARS-1"]`),
				ExpectError: expectError(`unknown or disabled region MARS-1`),
			},
			{
				Config:      monitorWith(name, `escalation_policy_id = "`+unknownUUID+`"`),
				ExpectError: expectError(`unknown escalation policy ` + unknownUUID),
			},
		},
	})
}

func TestMonitorResource_importID(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("mon")

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: monitorWith(name)},
			{
				ResourceName:  monitorAddr,
				ImportState:   true,
				ImportStateId: "not-a-uuid",
				ExpectError:   expectError(`Invalid import ID`),
			},
			{
				ResourceName:  monitorAddr,
				ImportState:   true,
				ImportStateId: unknownUUID,
				ExpectError:   expectError(`Cannot import non-existent remote object`),
			},
			{
				// The ID is normalized to the lowercase form the API uses.
				ResourceName: monitorAddr,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return strings.ToUpper(s.RootModule().Resources[monitorAddr].Primary.ID), nil
				},
				ImportStateVerify: true,
			},
		},
	})
}

func monitorTyped(name, monitorType, target string, lines ...string) string {
	return fmt.Sprintf(`
resource "mihari_monitor" "test" {
  name   = %q
  type   = %q
  target = %q
  %s
}
`, name, monitorType, target, strings.Join(lines, "\n  "))
}
