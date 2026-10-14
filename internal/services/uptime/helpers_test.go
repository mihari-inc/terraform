package uptime_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime/uptimefake"
)

func newEnv(t *testing.T) *acctest.Env {
	t.Helper()
	return acctest.New(t, acctest.Domain{
		Resources:   uptime.Resources(),
		DataSources: uptime.DataSources(),
		Fakes:       []func(*acctest.FakeAPI){uptimefake.Register},
	})
}

// IDs of the escalation policies and data sources seeded by fakeRefs.
const (
	policyA     = "00000000-0000-4000-b000-00000000000a"
	policyB     = "00000000-0000-4000-b000-00000000000b"
	sourceA     = "00000000-0000-4000-c000-00000000000a"
	sourceB     = "00000000-0000-4000-c000-00000000000b"
	unknownUUID = "00000000-0000-4000-8fff-ffffffffffff"
)

// fakeRefs stands in for the escalation and telemetry domains: it answers
// the "escalation_policy" and "data_source" lookups the uptime fake uses to
// validate references. Tests using it run against the fake only.
type fakeRefs struct {
	env      *acctest.Env
	policies map[string]string
	sources  map[string]string
}

func seedRefs(t *testing.T, env *acctest.Env) *fakeRefs {
	t.Helper()
	if env.Real {
		t.Skip("references objects of other domains; covered against the fake")
	}
	refs := &fakeRefs{
		env:      env,
		policies: map[string]string{policyA: "Primary on-call", policyB: "Business hours"},
		sources:  map[string]string{sourceA: "api-logs", sourceB: "web-errors"},
	}
	env.Fake.Do(func() {
		env.Fake.RegisterLookup("escalation_policy", func(id string) (string, bool) {
			name, ok := refs.policies[id]
			return name, ok
		})
		env.Fake.RegisterLookup("data_source", func(id string) (string, bool) {
			name, ok := refs.sources[id]
			return name, ok
		})
	})
	return refs
}

// deletePolicy simulates deleting a policy in the web UI (the platform's
// foreign key then sets the monitor's escalationPolicyId to NULL).
func (r *fakeRefs) deletePolicy(id string) {
	r.env.Fake.Do(func() { delete(r.policies, id) })
}

// captureID stores the ID of addr after a step, for out-of-band changes.
func captureID(addr string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s is not in the state", addr)
		}
		*dst = rs.Primary.ID
		return nil
	}
}

// mustDo runs an out-of-band API call in a PreConfig hook.
func mustDo(t *testing.T, what string, fn func(ctx context.Context) error) func() {
	return func() {
		t.Helper()
		if err := fn(context.Background()); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
}

// checkDestroyed verifies that no monitor or heartbeat of the test survives.
func checkDestroyed(env *acctest.Env) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()
		for _, rs := range s.RootModule().Resources {
			var err error
			switch rs.Type {
			case "mihari_monitor":
				_, err = uptime.GetMonitor(ctx, env.Client, rs.Primary.ID)
			case "mihari_heartbeat":
				_, err = uptime.GetHeartbeat(ctx, env.Client, rs.Primary.ID)
			default:
				continue
			}
			if err == nil {
				return fmt.Errorf("%s %s still exists", rs.Type, rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

// expectError matches words across Terraform's line wrapping of diagnostics.
func expectError(words string) *regexp.Regexp {
	parts := strings.Fields(words)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile(strings.Join(parts, `\s+`))
}
