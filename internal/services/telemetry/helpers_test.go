package telemetry_test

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
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry/telemetryfake"
)

const (
	sourcesPath = "/v1/telemetry/sources/"
	appsPath    = "/v1/errors/applications/"
)

var (
	tokenRE     = regexp.MustCompile(`^mih_ingest_[0-9a-f]{40}$`)
	prefixRE    = regexp.MustCompile(`^mih_ingest_`)
	publicKeyRE = regexp.MustCompile(`^[0-9a-f]{32}$`)
	dsnRE       = regexp.MustCompile(`^https?://[0-9a-f]{32}@[^/]+/v1/ingest/sentry/[0-9]+$`)
)

func newEnv(t *testing.T) *acctest.Env {
	t.Helper()
	return acctest.New(t, acctest.Domain{
		Resources:   telemetry.Resources(),
		DataSources: telemetry.DataSources(),
		Fakes:       []func(*acctest.FakeAPI){telemetryfake.Register},
	})
}

// wordsRE matches a message whatever the line wrapping Terraform applies.
func wordsRE(message string) *regexp.Regexp {
	return regexp.MustCompile(strings.Join(strings.Fields(regexp.QuoteMeta(message)), `\s+`))
}

// captureID stores the ID of addr (from the state after the step) in dst.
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

// deleteOutOfBand deletes an object behind Terraform's back (web app).
func deleteOutOfBand(t *testing.T, env *acctest.Env, basePath string, id *string) func() {
	return func() {
		if err := env.Client.Delete(context.Background(), basePath+*id); err != nil {
			t.Fatalf("out-of-band delete of %s: %v", *id, err)
		}
	}
}

// rotateOutOfBand rotates the ingest token behind Terraform's back.
func rotateOutOfBand(t *testing.T, env *acctest.Env, basePath string, id *string) func() {
	return func() {
		if err := env.Client.Post(context.Background(), basePath+*id+"/rotate-token", nil, nil); err != nil {
			t.Fatalf("out-of-band rotation of %s: %v", *id, err)
		}
	}
}

// checkDestroyed verifies that every object of resourceType left the API.
func checkDestroyed(env *acctest.Env, resourceType, basePath string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			err := env.Client.Get(context.Background(), basePath+rs.Primary.ID, nil, nil)
			if err == nil {
				return fmt.Errorf("%s %s still exists", resourceType, rs.Primary.ID)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking %s %s: %w", resourceType, rs.Primary.ID, err)
			}
		}
		return nil
	}
}

// importedWithoutToken checks that an imported instance has no ingest token.
func importedWithoutToken(states []*terraform.InstanceState) error {
	if len(states) != 1 {
		return fmt.Errorf("expected 1 imported instance, got %d", len(states))
	}
	if v := states[0].Attributes["ingest_token"]; v != "" {
		return fmt.Errorf("expected a null ingest_token after import, got a value")
	}
	if v := states[0].Attributes["token_prefix"]; !prefixRE.MatchString(v) {
		return fmt.Errorf("expected token_prefix after import, got %q", v)
	}
	return nil
}

// expectRotations checks how many rotate-token calls the fake received for
// *id so far — a rotation is never silent, nor triggered by creation. It
// always passes against a real API (no request log there).
func expectRotations(env *acctest.Env, basePath string, id *string, want int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if env.Fake == nil {
			return nil
		}
		target := "POST " + basePath + *id + "/rotate-token"
		got := 0
		env.Fake.Do(func() {
			for _, r := range env.Fake.Requests {
				if r == target {
					got++
				}
			}
		})
		if got != want {
			return fmt.Errorf("expected %d rotate-token call(s) for %s, got %d", want, *id, got)
		}
		return nil
	}
}
