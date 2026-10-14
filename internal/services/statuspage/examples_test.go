package statuspage_test

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

const examplesDir = "../../../examples"

func readExample(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(examplesDir, rel))
	if err != nil {
		t.Fatalf("reading example: %v", err)
	}
	return string(raw)
}

// The registry examples must apply cleanly: they are documentation users
// copy. (The component example also needs mihari_monitor/mihari_heartbeat
// from the uptime package: it is applied by the provider-level tests.)
func TestExamples(t *testing.T) {
	skipInRealMode(t, "the examples use fixed slugs; checked against the fake only")
	env := newEnv(t)
	page := readExample(t, "resources/mihari_status_page/resource.tf")
	dataSource := readExample(t, "data-sources/mihari_status_page/data-source.tf")
	sections := readExample(t, "resources/mihari_status_page_section/resource.tf")
	vars := config.Variables{"internal_status_password": config.StringVariable("example-password")}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:          page,
				ConfigVariables: vars,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("mihari_status_page.public", attr("announcement").AtMapKey("level"), knownvalue.StringExact("warning")),
					statecheck.ExpectKnownValue("mihari_status_page.internal", attr("password_protected"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("mihari_status_page.internal", attr("allowed_ips"), matchableAllowList{size: 2}),
				},
			},
			{
				// The data source example, against the page created above.
				Config:          page + dataSource,
				ConfigVariables: vars,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs("data.mihari_status_page.public", attr("id"),
						"mihari_status_page.public", attr("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs("mihari_status_page_component.search", attr("status_page_id"),
						"mihari_status_page.public", attr("id"), compare.ValuesSame()),
				},
			},
			{
				Config: sections,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("mihari_status_page_section.core", attr("position"), knownvalue.Int64Exact(0)),
					statecheck.ExpectKnownValue("mihari_status_page_section.integrations", attr("collapsible"), knownvalue.Bool(false)),
				},
			},
		},
	})
}

// matchableAllowList checks an allowed_ips set of size entries that the
// public page can match: it matches IPv4 CIDR blocks, but IPv6 visitors by
// exact address only, so an IPv6 block in an example would teach users to
// lock out every IPv6 visitor.
type matchableAllowList struct{ size int }

func (c matchableAllowList) CheckValue(v any) error {
	entries, ok := v.([]any)
	if !ok {
		return fmt.Errorf("expected a set, got %T", v)
	}
	if len(entries) != c.size {
		return fmt.Errorf("expected %d entries, got %d", c.size, len(entries))
	}
	for _, e := range entries {
		entry, _ := e.(string)
		if p, err := netip.ParsePrefix(entry); err == nil && !p.Addr().Is4() {
			return fmt.Errorf("%q is an IPv6 CIDR block: the public page matches IPv6 visitors by exact address only", entry)
		}
	}
	return nil
}

func (c matchableAllowList) String() string {
	return fmt.Sprintf("%d IPv4 addresses or blocks, or exact IPv6 addresses", c.size)
}
