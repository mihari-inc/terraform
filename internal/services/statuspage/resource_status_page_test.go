package statuspage_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage/statuspagefake"
)

const pageRes = "mihari_status_page.test"

func TestStatusPageResource_lifecycle(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	full := pageConfig(name+" renamed", slug, `
  subdomain           = "`+slug+`-v"
  headline            = "All systems go"
  website_url         = "https://example.com"
  brand_color         = "#4f46e5"
  brand_color_to      = "#06b6d4"
  custom_css          = ".banner { border-radius: 0; }"
  meta_title          = "Example status"
  meta_description    = "Live status of Example"
  default_locale      = "fr"
  locales             = ["en", "fr"]
  is_public           = false
  hide_watermark      = true
  show_overall_banner = false
  show_uptime_history = false
  show_uptime_pct     = false
  show_response_times = true
  noindex             = true
  theme               = "dark"
  history_window      = 30
  announcement = {
    enabled = true
    text    = "Database maintenance tonight"
    level   = "warning"
  }
`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: pageConfig(name, slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionCreate),
					plancheck.ExpectUnknownValue(pageRes, attr("id")),
					// Documented defaults are known at plan time.
					plancheck.ExpectKnownValue(pageRes, attr("is_public"), knownvalue.Bool(true)),
					plancheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("system")),
					plancheck.ExpectKnownValue(pageRes, attr("history_window"), knownvalue.Int64Exact(90)),
					plancheck.ExpectUnknownValue(pageRes, attr("locales")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(pageRes, attr("id")),
					statecheck.ExpectKnownValue(pageRes, attr("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(pageRes, attr("slug"), knownvalue.StringExact(slug)),
					statecheck.ExpectKnownValue(pageRes, attr("subdomain"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("en")),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("en")})),
					statecheck.ExpectKnownValue(pageRes, attr("is_public"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("hide_watermark"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("show_overall_banner"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("show_uptime_history"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("show_uptime_pct"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("show_response_times"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("noindex"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("allowed_ips"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("password_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("custom_domain"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("public_url"), knownvalue.StringRegexp(regexp.MustCompile(slug))),
					statecheck.ExpectKnownValue(pageRes, attr("created_at"), knownvalue.NotNull()),
				},
			},
			{ResourceName: pageRes, ImportState: true, ImportStateVerify: true},
			{
				ResourceName:  pageRes,
				ImportState:   true,
				ImportStateId: "not-a-uuid",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
			{
				// Every mutable attribute, in place.
				Config: full,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("id"), knownvalue.NotNull()),
					plancheck.ExpectKnownValue(pageRes, attr("created_at"), knownvalue.NotNull()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(pageRes, attr("id")),
					statecheck.ExpectKnownValue(pageRes, attr("name"), knownvalue.StringExact(name+" renamed")),
					statecheck.ExpectKnownValue(pageRes, attr("subdomain"), knownvalue.StringExact(slug+"-v")),
					statecheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.StringExact("All systems go")),
					statecheck.ExpectKnownValue(pageRes, attr("website_url"), knownvalue.StringExact("https://example.com")),
					statecheck.ExpectKnownValue(pageRes, attr("brand_color"), knownvalue.StringExact("#4f46e5")),
					statecheck.ExpectKnownValue(pageRes, attr("brand_color_to"), knownvalue.StringExact("#06b6d4")),
					statecheck.ExpectKnownValue(pageRes, attr("custom_css"), knownvalue.StringExact(".banner { border-radius: 0; }")),
					statecheck.ExpectKnownValue(pageRes, attr("meta_title"), knownvalue.StringExact("Example status")),
					statecheck.ExpectKnownValue(pageRes, attr("meta_description"), knownvalue.StringExact("Live status of Example")),
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("fr")),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("en"), knownvalue.StringExact("fr"),
					})),
					statecheck.ExpectKnownValue(pageRes, attr("is_public"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("hide_watermark"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("show_overall_banner"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("show_uptime_history"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("show_uptime_pct"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("show_response_times"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("noindex"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("dark")),
					statecheck.ExpectKnownValue(pageRes, attr("history_window"), knownvalue.Int64Exact(30)),
					statecheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"enabled": knownvalue.Bool(true),
						"text":    knownvalue.StringExact("Database maintenance tonight"),
						"level":   knownvalue.StringExact("warning"),
					})),
					statecheck.ExpectKnownValue(pageRes, attr("public_url"), knownvalue.NotNull()),
				},
			},
			{ResourceName: pageRes, ImportState: true, ImportStateVerify: true},
			{
				// Back to the minimal configuration: nullable fields are
				// cleared, toggles return to their defaults, the banner is
				// removed; the locales (only managed when set) are kept.
				Config: pageConfig(name, slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.Null()),
					plancheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.Null()),
					plancheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("system")),
					// Left to the web UI: not predicted by an update, kept by the apply.
					plancheck.ExpectUnknownValue(pageRes, attr("default_locale")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(pageRes, attr("id")),
					statecheck.ExpectKnownValue(pageRes, attr("subdomain"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("website_url"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("brand_color"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("brand_color_to"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("custom_css"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("meta_title"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("meta_description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("is_public"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("hide_watermark"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("show_overall_banner"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(pageRes, attr("show_response_times"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("noindex"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("system")),
					statecheck.ExpectKnownValue(pageRes, attr("history_window"), knownvalue.Int64Exact(90)),
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("fr")),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListSizeExact(2)),
				},
			},
			{
				// The banner defaults: a draft (disabled) info banner.
				Config: pageConfig(name, slug, `
  announcement = {
    text = "Heads-up"
  }
`),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(pageRes, attr("id")),
					statecheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"enabled": knownvalue.Bool(false),
						"text":    knownvalue.StringExact("Heads-up"),
						"level":   knownvalue.StringExact("info"),
					})),
				},
			},
			{ResourceName: pageRes, ImportState: true, ImportStateVerify: true},
		},
	})
}

// Changing the slug destroys and recreates the page (the API refuses it).
func TestStatusPageResource_slugRequiresReplace(t *testing.T) {
	env := newEnv(t)
	name := acctest.RandomName("page")
	slug1, slug2 := slugName("sp"), slugName("sp")
	differentID := statecheck.CompareValue(compare.ValuesDiffer())

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:            pageConfig(name, slug1, ""),
				ConfigStateChecks: []statecheck.StateCheck{differentID.AddStateValue(pageRes, attr("id"))},
			},
			{
				Config: pageConfig(name, slug2, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(pageRes, attr("id")),
					statecheck.ExpectKnownValue(pageRes, attr("slug"), knownvalue.StringExact(slug2)),
				},
			},
		},
	})
}

// A page deleted outside Terraform is planned for creation again.
func TestStatusPageResource_deletedOutsideTerraform(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: pageConfig(name, slug, ""),
				Check:  captureID(pageRes, &pageID),
			},
			{
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					return statuspage.DeleteStatusPage(ctx, env.Client, pageID)
				}),
				Config: pageConfig(name, slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

// Settings edited in the web UI: authoritative attributes are reverted,
// attributes the configuration does not manage (locales) are left alone.
func TestStatusPageResource_driftFromWebUI(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string
	config := pageConfig(name, slug, `  headline = "Managed headline"`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: config, Check: captureID(pageRes, &pageID)},
			{
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
						Headline:     client.Value("Edited in the UI"),
						Theme:        client.Value("dark"),
						Announcement: client.Value(statuspage.Announcement{Enabled: true, Text: "UI banner", Level: "critical"}),
						Locales:      client.Value([]string{"en", "de"}),
					})
					return err
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.StringExact("Managed headline")),
					plancheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("system")),
					plancheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.Null()),
					// Not managed: not predicted by the update, kept by the apply.
					plancheck.ExpectUnknownValue(pageRes, attr("locales")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("headline"), knownvalue.StringExact("Managed headline")),
					statecheck.ExpectKnownValue(pageRes, attr("theme"), knownvalue.StringExact("system")),
					statecheck.ExpectKnownValue(pageRes, attr("announcement"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("en"), knownvalue.StringExact("de"),
					})),
				},
			},
			{
				// The web editor saves an empty, disabled banner when the
				// announcement form is left blank: not drift for a
				// configuration without announcement.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
						Announcement: client.Value(statuspage.Announcement{Enabled: false, Text: "", Level: "info"}),
					})
					return err
				}),
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}

// The IP allow-list: set, changed, removed (sent as [] — not left behind).
func TestStatusPageResource_allowedIPs(t *testing.T) {
	skipPaidInRealMode(t)
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	apiAllowedIPs := func(want ...string) func(context.Context) error {
		return func(ctx context.Context) error {
			page, err := statuspage.GetStatusPage(ctx, env.Client, pageID)
			if err != nil {
				return err
			}
			if fmt.Sprint(page.AllowedIPs) != fmt.Sprint(want) {
				return fmt.Errorf("API allowedIps = %v, want %v", page.AllowedIPs, want)
			}
			return nil
		}
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: pageConfig(name, slug, `  allowed_ips = ["203.0.113.7", "10.0.0.0/8", "2001:db8::/32"]`),
				Check:  captureID(pageRes, &pageID),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("allowed_ips"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("203.0.113.7"),
						knownvalue.StringExact("10.0.0.0/8"),
						knownvalue.StringExact("2001:db8::/32"),
					})),
				},
			},
			{ResourceName: pageRes, ImportState: true, ImportStateVerify: true},
			{
				Config: pageConfig(name, slug, `  allowed_ips = ["198.51.100.0/24"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("allowed_ips"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("198.51.100.0/24"),
					})),
				},
			},
			{
				// Removing the attribute removes the restriction server-side.
				Config: pageConfig(name, slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("allowed_ips"), knownvalue.Null()),
				},
			},
			{
				// The removal reached the API ([] sent, not the key omitted);
				// an explicit empty set is kept as such in the state.
				PreConfig: outOfBand(t, apiAllowedIPs()),
				Config:    pageConfig(name, slug, `  allowed_ips = []`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("allowed_ips"), knownvalue.SetSizeExact(0)),
				},
			},
		},
	})
}

// password_wo is write-only: it is sent on create and when
// password_wo_version changes, cleared when both are removed, and re-sent
// when the protection was removed outside Terraform.
func TestStatusPageResource_password(t *testing.T) {
	skipPaidInRealMode(t)
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	withPassword := func(password string, version int, extra string) string {
		return pageConfig(name, slug, fmt.Sprintf("  password_wo = %q\n  password_wo_version = %d\n%s", password, version, extra))
	}
	// expectPassword checks what the fake received (plain text, write count).
	expectPassword := func(want string, writes int) resource.TestCheckFunc {
		return fakeOnly(env, func(f *acctest.FakeAPI) error {
			got, set := statuspagefake.Password(f, pageID)
			if want == "" && set {
				return fmt.Errorf("password = %q, want none", got)
			}
			if want != "" && got != want {
				return fmt.Errorf("password = %q (set=%v), want %q", got, set, want)
			}
			if n := statuspagefake.PasswordWrites(f, pageID); n != writes {
				return fmt.Errorf("password sent %d times, want %d", n, writes)
			}
			return nil
		})
	}
	protected := func(want bool) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(want))
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: withPassword("first-secret", 1, ""),
				Check:  resource.ComposeTestCheckFunc(captureID(pageRes, &pageID), expectPassword("first-secret", 1)),
				ConfigStateChecks: []statecheck.StateCheck{
					protected(true),
					// Never stored.
					statecheck.ExpectKnownValue(pageRes, attr("password_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue(pageRes, attr("password_wo_version"), knownvalue.Int64Exact(1)),
				},
			},
			{
				// A new password without a new version is not a change.
				Config: withPassword("ignored-secret", 1, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				Check: expectPassword("first-secret", 1),
			},
			{
				// Other updates do not re-send (re-hash) the password.
				Config: withPassword("first-secret", 1, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(true)),
				}},
				Check:             expectPassword("first-secret", 1),
				ConfigStateChecks: []statecheck.StateCheck{protected(true)},
			},
			{
				// Rotation.
				Config: withPassword("second-secret", 2, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(true)),
				}},
				Check:             expectPassword("second-secret", 2),
				ConfigStateChecks: []statecheck.StateCheck{protected(true)},
			},
			{
				ResourceName:            pageRes,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo_version"},
			},
			{
				// Protection removed in the web UI: Terraform plans to
				// restore it and sends the configured password again.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
						Password: client.Value(""),
					})
					return err
				}),
				Config: withPassword("second-secret", 2, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(true)),
				}},
				Check:             expectPassword("second-secret", 3),
				ConfigStateChecks: []statecheck.StateCheck{protected(true)},
			},
			{
				// Removing both attributes removes the protection.
				Config: pageConfig(name, slug, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(false)),
				}},
				Check: expectPassword("", 3),
				ConfigStateChecks: []statecheck.StateCheck{
					protected(false),
					statecheck.ExpectKnownValue(pageRes, attr("password_wo_version"), knownvalue.Null()),
				},
			},
			{
				// Not managed by Terraform any more: a password set in the
				// web UI is left alone.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
						Password: client.Value("ui-secret"),
					})
					return err
				}),
				Config: pageConfig(name, slug, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				Check:             expectPassword("ui-secret", 4),
				ConfigStateChecks: []statecheck.StateCheck{protected(true)},
			},
			{
				// Managing it again replaces the UI password.
				Config: withPassword("third-secret", 1, `  headline = "Private"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
				}},
				Check:             expectPassword("third-secret", 5),
				ConfigStateChecks: []statecheck.StateCheck{protected(true)},
			},
		},
	})
}

// Creating a protected page sends the password in the create call itself.
func TestStatusPageResource_passwordFromVariable(t *testing.T) {
	skipPaidInRealMode(t)
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	config := `
variable "page_password" {
  type      = string
  sensitive = true
  ephemeral = true
  default   = "from-a-variable"
}
` + pageConfig(name, slug, `
  password_wo         = var.page_password
  password_wo_version = 7
`)
	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeTestCheckFunc(
				captureID(pageRes, &pageID),
				fakeOnly(env, func(f *acctest.FakeAPI) error {
					if got, _ := statuspagefake.Password(f, pageID); got != "from-a-variable" {
						return fmt.Errorf("password = %q", got)
					}
					return nil
				}),
			),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(pageRes, attr("password_protected"), knownvalue.Bool(true)),
			},
		}},
	})
}

func TestStatusPageResource_validation(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	invalid := func(body, pattern string) resource.TestStep {
		return resource.TestStep{Config: pageConfig(name, slug, body), PlanOnly: true, ExpectError: expectError(pattern)}
	}
	env.Test(resource.TestCase{
		Steps: []resource.TestStep{
			{Config: pageConfig(name, "Not_A_Label", ""), PlanOnly: true, ExpectError: expectError(`slug must be a DNS label`)},
			{Config: pageConfig(name, "-leading-dash", ""), PlanOnly: true, ExpectError: expectError(`slug must be a DNS label`)},
			{Config: pageConfig(" "+name, slug, ""), PlanOnly: true, ExpectError: expectError(`Surrounding whitespace`)},
			invalid(`  subdomain = "UPPER"`, `subdomain must be a DNS label`),
			invalid(`  theme = "blue"`, `value must be one of`),
			invalid(`  history_window = 15`, `value must be one of`),
			invalid(`  headline = ""`, `string length must be at least 1`),
			invalid(`  locales = []`, `list must contain at least 1 elements`),
			invalid(`  locales = ["en", "en"]`, `Duplicate List Value`),
			invalid(`
  default_locale = "de"
  locales        = ["en", "fr"]
`, `locales must contain default_locale`),
			invalid(`  default_locale = "not a locale"`, `must be a locale code`),
			// Unset default_locale: the server default (en) must be listed.
			invalid(`  locales = ["fr"]`, `locales must contain the server default default_locale \(en\)`),
			invalid(`  allowed_ips = ["999.1.1.1"]`, `Invalid IP address or CIDR block`),
			invalid(`  allowed_ips = ["10.0.0.0/33"]`, `Invalid IP address or CIDR block`),
			invalid(`  announcement = { text = "x", level = "loud" }`, `value must be one of`),
			invalid(`  announcement = { enabled = true }`, `Missing required argument|attribute "text" is required`),
			invalid(`  password_wo = "secret"`, `These attributes must be configured together`),
			invalid(`  password_wo_version = 1`, `These attributes must be configured together`),
			invalid("  password_wo = \"\"\n  password_wo_version = 1", `string length must be at least 1`),
		},
	})
}

// Global slug/subdomain uniqueness (409) surfaces as an actionable error.
func TestStatusPageResource_conflicts(t *testing.T) {
	skipPaidInRealMode(t) // two pages
	env := newEnv(t)
	slugA, slugB := slugName("sp"), slugName("sp")
	base := fmt.Sprintf(`
resource "mihari_status_page" "a" {
  name = "A"
  slug = %q
}
`, slugA)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: base},
			{
				Config: base + fmt.Sprintf(`
resource "mihari_status_page" "b" {
  name       = "B"
  slug       = %q
  depends_on = [mihari_status_page.a]
}
`, slugA),
				ExpectError: expectError(`HTTP 409[\s\S]*slug is already in use[\s\S]*conflicts with an existing one`),
			},
			{
				// A subdomain may not shadow another page's slug.
				Config: base + fmt.Sprintf(`
resource "mihari_status_page" "b" {
  name       = "B"
  slug       = %q
  subdomain  = %q
  depends_on = [mihari_status_page.a]
}
`, slugB, slugA),
				ExpectError: expectError(`HTTP 409[\s\S]*subdomain is already in use`),
			},
			{
				// Nor may a slug take over another page's subdomain.
				Config: fmt.Sprintf(`
resource "mihari_status_page" "a" {
  name      = "A"
  slug      = %q
  subdomain = %q
}

resource "mihari_status_page" "b" {
  name       = "B"
  slug       = %q
  depends_on = [mihari_status_page.a]
}
`, slugA, slugB, slugB),
				ExpectError: expectError(`HTTP 409[\s\S]*slug is already in use as another status page`),
			},
		},
	})
}

// Plan limits of the Free plan (403) name the cause.
func TestStatusPageResource_freePlan(t *testing.T) {
	skipInRealMode(t, "switches the fake organization to the Free plan")
	env := newEnv(t)
	statuspagefake.SetFreePlan(env.Fake, true)
	slugA, slugB := slugName("sp"), slugName("sp")
	page := func(label, slug, extra string) string {
		return fmt.Sprintf(`
resource "mihari_status_page" %q {
  name = %q
  slug = %q
%s
}
`, label, label, slug, extra)
	}

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config:      page("a", slugA, "  password_wo = \"secret\"\n  password_wo_version = 1"),
				ExpectError: expectError(`HTTP 403[\s\S]*password protection[\s\S]*plan limit or a Platform-only feature`),
			},
			{
				Config:      page("a", slugA, `  allowed_ips = ["203.0.113.7"]`),
				ExpectError: expectError(`HTTP 403[\s\S]*IP allowlist`),
			},
			{Config: page("a", slugA, "")},
			{
				Config:      page("a", slugA, "") + page("b", slugB, ""),
				ExpectError: expectError(`HTTP 403[\s\S]*Quota exceeded`),
			},
		},
	})
}

// default_locale and locales are only managed when set; the plan refuses a
// combination the API would refuse (the default locale must be listed).
func TestStatusPageResource_locales(t *testing.T) {
	env := newEnv(t)
	name, slug := acctest.RandomName("page"), slugName("sp")
	var pageID string

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{
				Config: pageConfig(name, slug, "  default_locale = \"fr\"\n  locales = [\"fr\", \"en\"]"),
				Check:  captureID(pageRes, &pageID),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("fr")),
					// Order is the public language switcher order.
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("fr"), knownvalue.StringExact("en"),
					})),
				},
			},
			{
				// default_locale is no longer configured but still "fr".
				Config:      pageConfig(name, slug, `  locales = ["en"]`),
				ExpectError: expectError(`locales must contain the current default_locale \(fr\)`),
			},
			{
				Config: pageConfig(name, slug, "  default_locale = \"en\"\n  locales = [\"en\"]"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(pageRes, plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("default_locale"), knownvalue.StringExact("en")),
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListSizeExact(1)),
				},
			},
			{
				// Unmanaged again: a translation added in the web UI is not drift.
				PreConfig: outOfBand(t, func(ctx context.Context) error {
					_, err := statuspage.UpdateStatusPage(ctx, env.Client, pageID, statuspage.StatusPageRequest{
						Locales: client.Value([]string{"en", "ja"}),
					})
					return err
				}),
				Config: pageConfig(name, slug, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(pageRes, attr("locales"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.StringExact("en"), knownvalue.StringExact("ja"),
					})),
				},
			},
		},
	})
}
