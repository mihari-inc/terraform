package statuspage_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

func TestStatusPageDataSource(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	config := pageConfig(name, slug, `
  headline       = "Live status"
  theme          = "dark"
  history_window = 7
  announcement = {
    enabled = true
    text    = "Read-only mode"
    level   = "critical"
  }
`) + `
data "mihari_status_page" "by_id" {
  id = mihari_status_page.test.id
}

data "mihari_status_page" "by_slug" {
  slug = mihari_status_page.test.slug
}

data "mihari_status_page" "by_upper_id" {
  id = upper(mihari_status_page.test.id)
}
`
	same := func(ds, attribute string) statecheck.StateCheck {
		return statecheck.CompareValuePairs(pageRes, attr(attribute), ds, attr(attribute), compare.ValuesSame())
	}
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.mihari_status_page.by_id", "data.mihari_status_page.by_slug"} {
		for _, a := range []string{"id", "slug", "name", "subdomain", "custom_domain", "public_url", "headline",
			"website_url", "brand_color", "brand_color_to", "custom_css", "meta_title", "meta_description",
			"default_locale", "locales", "is_public", "password_protected", "hide_watermark", "show_overall_banner",
			"show_uptime_history", "show_uptime_pct", "show_response_times", "noindex", "theme", "history_window",
			"announcement", "created_at"} {
			checks = append(checks, same(ds, a))
		}
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, attr("allowed_ips"), knownvalue.SetSizeExact(0)),
			statecheck.ExpectKnownValue(ds, attr("updated_at"), knownvalue.NotNull()),
		)
	}
	checks = append(checks,
		statecheck.ExpectKnownValue("data.mihari_status_page.by_upper_id", attr("id"),
			knownvalue.StringRegexp(regexp.MustCompile(`^[0-9A-F-]{36}$`))),
		statecheck.CompareValuePairs(pageRes, attr("slug"), "data.mihari_status_page.by_upper_id", attr("slug"), compare.ValuesSame()),
	)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config, ConfigStateChecks: checks},
			{
				Config: config + `
data "mihari_status_page" "missing_slug" {
  slug = "tf-acc-no-such-page-0"
}
`,
				ExpectError: expectError(`Status page not found[\s\S]*No status page of the organization has the slug`),
			},
		},
	})
}

func TestStatusPageDataSource_errors(t *testing.T) {
	env := newEnv(t)
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config:      `data "mihari_status_page" "x" {}`,
				ExpectError: expectError(`Invalid Attribute Combination`),
			},
			{
				Config: `
data "mihari_status_page" "x" {
  id   = "00000000-0000-4000-8000-000000000001"
  slug = "acme"
}
`,
				ExpectError: expectError(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "mihari_status_page" "x" { id = "acme" }`,
				ExpectError: expectError(`must be a UUID`),
			},
			{
				Config:      `data "mihari_status_page" "x" { slug = "Not A Slug" }`,
				ExpectError: expectError(`slug must be a DNS label`),
			},
			{
				Config:      `data "mihari_status_page" "x" { id = "00000000-0000-4000-8000-0000000fffff" }`,
				ExpectError: expectError(`Status page not found[\s\S]*has the ID`),
			},
		},
	})
}
