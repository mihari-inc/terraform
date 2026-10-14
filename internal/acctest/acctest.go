// Package acctest runs the provider's Terraform-level tests in two modes:
//
//   - FAKE (default): every test starts an in-process fake of the Mihari `/v1`
//     API (FakeAPI) and runs the real Terraform CLI against it through
//     resource.UnitTest. No network, no token, runs in CI on every change.
//   - REAL: with TF_ACC=1, MIHARI_API_URL and MIHARI_API_TOKEN set, the very
//     same test cases run against a real platform through resource.Test.
//
// Tests never write a provider block: in fake mode the provider defaults point
// at the fake, in real mode they come from the environment.
package acctest

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/organization"
)

const (
	// EnvUserEmail is the email of an ACTIVE member (with a user account) of the
	// acceptance-test organization, used as escalation target / on-call participant.
	EnvUserEmail = "MIHARI_ACC_USER_EMAIL"
	// EnvSecondUserEmail optionally names a second active member (rotations of two).
	EnvSecondUserEmail = "MIHARI_ACC_USER_EMAIL_2"

	defaultRealUserEmail = "demo@mihari.io"
)

// Domain is the slice of the provider a test package exercises.
type Domain struct {
	Resources   []func() resource.Resource
	DataSources []func() datasource.DataSource
	// Fakes register the fake API routes of the domain (fake mode only).
	Fakes []func(*FakeAPI)
}

// Env is one test's environment: a provider wired to either the fake or a real API.
type Env struct {
	t *testing.T
	// Real is true when running against a real platform.
	Real bool
	// Fake is the in-process API (nil in real mode).
	Fake *FakeAPI
	// Client talks to the same API as the provider — for out-of-band changes
	// (PreConfig) and destroy checks.
	Client *client.Client

	factories map[string]func() (tfprotov6.ProviderServer, error)
}

// RealMode reports whether the environment asks for tests against a real API.
func RealMode() bool {
	return os.Getenv("TF_ACC") != "" && os.Getenv(framework.EnvAPIURL) != "" && os.Getenv(framework.EnvAPIToken) != ""
}

// New prepares an Env for t.
func New(t *testing.T, d Domain) *Env {
	t.Helper()
	e := &Env{t: t, Real: RealMode()}

	opts := framework.Options{
		Version:     "test",
		Resources:   d.Resources,
		DataSources: append(organization.DataSources(), d.DataSources...),
	}

	var err error
	if e.Real {
		e.Client, err = client.New(client.Config{
			BaseURL:   os.Getenv(framework.EnvAPIURL),
			Token:     os.Getenv(framework.EnvAPIToken),
			UserAgent: "terraform-provider-mihari/acctest",
		})
	} else {
		e.Fake = NewFakeAPI(t, d.Fakes...)
		opts.DefaultAPIURL = e.Fake.URL
		opts.DefaultAPIToken = e.Fake.Token
		e.Client, err = client.New(client.Config{
			BaseURL: e.Fake.URL, Token: e.Fake.Token, UserAgent: "terraform-provider-mihari/acctest", MaxRetries: -1,
		})
	}
	if err != nil {
		t.Fatalf("acctest: building client: %v", err)
	}

	e.factories = map[string]func() (tfprotov6.ProviderServer, error){
		"mihari": providerserver.NewProtocol6WithError(framework.New(opts)()),
	}
	return e
}

// Test runs tc against the Env's API. Steps must not declare a provider block.
func (e *Env) Test(tc tfresource.TestCase) {
	e.t.Helper()
	tc.ProtoV6ProviderFactories = e.factories
	if e.Real {
		tfresource.Test(e.t, tc)
		return
	}
	tfresource.UnitTest(e.t, tc)
}

// Factories exposes the provider factories (for tests that drive
// tfresource directly).
func (e *Env) Factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return e.factories
}

// UserEmail is the email of an active member with a user account.
func (e *Env) UserEmail() string {
	if !e.Real {
		return FakeOwnerEmail
	}
	if v := strings.TrimSpace(os.Getenv(EnvUserEmail)); v != "" {
		return v
	}
	return defaultRealUserEmail
}

// SecondUserEmail is another active member, or "" when the real
// organization does not provide one (tests then skip multi-member steps).
func (e *Env) SecondUserEmail() string {
	if !e.Real {
		return FakeResponderEmail
	}
	return strings.TrimSpace(os.Getenv(EnvSecondUserEmail))
}

// RandomName returns a unique, lowercase, DNS-label-safe name:
// RandomName("mon") == "tf-acc-mon-1234567890123456789".
func RandomName(prefix string) string {
	return strings.ToLower(tfacctest.RandomWithPrefix("tf-acc-" + prefix))
}

// AccentedName returns a unique name of exactly n characters: RandomName(prefix)
// padded with "é", so it takes about twice as many bytes as characters. The
// API limits names in characters, not bytes.
func AccentedName(prefix string, n int) string {
	name := RandomName(prefix) + "-"
	return name + strings.Repeat("é", max(0, n-utf8.RuneCountInString(name)))
}
