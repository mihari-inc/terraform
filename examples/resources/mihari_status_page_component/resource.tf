resource "mihari_status_page" "public" {
  name = "Acme status"
  slug = "acme"
}

resource "mihari_status_page_section" "core" {
  status_page_id = mihari_status_page.public.id
  title          = "Core services"
  position       = 0
}

resource "mihari_monitor" "api" {
  name   = "API"
  type   = "http"
  target = "https://api.example.com/health"
}

resource "mihari_heartbeat" "billing" {
  name = "Nightly billing run"
  cron = "0 2 * * *"
}

# Shows the live state of the monitor (with its uptime history).
resource "mihari_status_page_component" "api" {
  status_page_id = mihari_status_page.public.id
  section_id     = mihari_status_page_section.core.id
  name           = "API"
  description    = "REST API and webhooks"
  monitor_id     = mihari_monitor.api.id
  position       = 0
}

# Shows the live state of the heartbeat, under a public name.
resource "mihari_status_page_component" "billing" {
  status_page_id = mihari_status_page.public.id
  section_id     = mihari_status_page_section.core.id
  name           = "billing-cron"
  display_name   = "Billing"
  heartbeat_id   = mihari_heartbeat.billing.id
  position       = 1
}

# A manual component: operators set its status in the web UI during an
# incident. `status` is left unset so that Terraform never reverts it.
resource "mihari_status_page_component" "support" {
  status_page_id = mihari_status_page.public.id
  section_id     = mihari_status_page_section.core.id
  name           = "Customer support"
  position       = 2
}
