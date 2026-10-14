package statuspage_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage/statuspagefake"
)

// envPaidFeatures opts real-mode runs into the tests of Platform add-ons
// (password protection, IP allow-list), which answer 403 on the Free plan.
const envPaidFeatures = "MIHARI_ACC_PAID_FEATURES"

func newEnv(t *testing.T, extraFakes ...func(*acctest.FakeAPI)) *acctest.Env {
	t.Helper()
	if !acctest.RealMode() {
		// Every fake-mode test owns its fake: safe to run in parallel. Real
		// runs stay sequential (status page quota of the test organization).
		t.Parallel()
	}
	return acctest.New(t, acctest.Domain{
		Resources:   statuspage.Resources(),
		DataSources: statuspage.DataSources(),
		Fakes:       append([]func(*acctest.FakeAPI){statuspagefake.Register}, extraFakes...),
	})
}

func skipPaidInRealMode(t *testing.T) {
	t.Helper()
	if acctest.RealMode() && os.Getenv(envPaidFeatures) == "" {
		t.Skipf("Platform add-on: set %s=1 to run against a Platform organization", envPaidFeatures)
	}
}

func skipInRealMode(t *testing.T, why string) {
	t.Helper()
	if acctest.RealMode() {
		t.Skip(why)
	}
}

// slugName returns a unique slug that is also a valid DNS label.
func slugName(prefix string) string {
	return acctest.RandomName(prefix)
}

func primary(s *terraform.State, addr string) (*terraform.InstanceState, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok || rs.Primary == nil {
		return nil, fmt.Errorf("%s not found in state", addr)
	}
	return rs.Primary, nil
}

// captureID stores the ID of addr in *dst (for PreConfig out-of-band edits).
func captureID(addr string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		is, err := primary(s, addr)
		if err != nil {
			return err
		}
		*dst = is.ID
		return nil
	}
}

// childImportID builds "<status_page_id>/<id>" for sections and components.
func childImportID(addr string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		is, err := primary(s, addr)
		if err != nil {
			return "", err
		}
		return is.Attributes["status_page_id"] + "/" + is.ID, nil
	}
}

// checkDestroyed verifies every status page object of the state is gone.
func checkDestroyed(env *acctest.Env) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()
		for _, rs := range s.RootModule().Resources {
			var err error
			switch rs.Type {
			case "mihari_status_page":
				_, err = statuspage.GetStatusPage(ctx, env.Client, rs.Primary.ID)
			case "mihari_status_page_section":
				_, err = statuspage.GetSection(ctx, env.Client, rs.Primary.Attributes["status_page_id"], rs.Primary.ID)
			case "mihari_status_page_component":
				_, err = statuspage.GetComponent(ctx, env.Client, rs.Primary.Attributes["status_page_id"], rs.Primary.ID)
			default:
				continue
			}
			if err == nil {
				return fmt.Errorf("%s %s still exists", rs.Type, rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking %s %s: %w", rs.Type, rs.Primary.ID, err)
			}
		}
		return nil
	}
}

// outOfBand runs fn against the API as a web UI user would, failing the test
// on error (PreConfig has no error return).
func outOfBand(t *testing.T, fn func(ctx context.Context) error) func() {
	return func() {
		t.Helper()
		if err := fn(context.Background()); err != nil {
			t.Fatalf("out-of-band change: %v", err)
		}
	}
}

func pageConfig(name, slug, body string) string {
	return fmt.Sprintf(`
resource "mihari_status_page" "test" {
  name = %q
  slug = %q
%s
}
`, name, slug, body)
}

func attr(name string) tfjsonpath.Path { return tfjsonpath.New(name) }

// expectError compiles pattern with every space matching any whitespace run:
// Terraform wraps diagnostic text at 78 columns.
func expectError(pattern string) *regexp.Regexp {
	return regexp.MustCompile(strings.ReplaceAll(pattern, " ", `\s+`))
}

// fakeOnly runs check against the fake (it inspects what the API received,
// which a real platform does not expose); it is a no-op in real mode.
func fakeOnly(env *acctest.Env, check func(f *acctest.FakeAPI) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if env.Fake == nil {
			return nil
		}
		return check(env.Fake)
	}
}

// fakeMonitorID / fakeHeartbeatID are seeded by withFakeSources.
const (
	fakeMonitorID   = "00000000-0000-4000-b000-00000000a001"
	fakeHeartbeatID = "00000000-0000-4000-b000-00000000b001"
)

// withFakeSources registers the "monitor" and "heartbeat" lookups the
// uptime domain owns, with one seeded object each, so component sources can
// be tested without the uptime package.
func withFakeSources(f *acctest.FakeAPI) {
	f.RegisterLookup("monitor", func(id string) (string, bool) {
		return "Seeded monitor", id == fakeMonitorID
	})
	f.RegisterLookup("heartbeat", func(id string) (string, bool) {
		return "Seeded heartbeat", id == fakeHeartbeatID
	})
}
