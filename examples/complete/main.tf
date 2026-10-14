terraform {
  required_providers {
    mihari = {
      source  = "mihari-inc/mihari"
      version = "~> 2.0"
    }
  }
}

# Token from MIHARI_API_TOKEN.
provider "mihari" {}

# People are referenced by the user ID of their membership.
data "mihari_member" "alice" {
  email = "alice@example.com"
}

data "mihari_member" "bob" {
  email = "bob@example.com"
}

# A weekly rotation: Alice from Monday 09:00 (Paris), Bob from Thursday 09:00.
resource "mihari_on_call_schedule" "primary" {
  name          = "Payments · primary"
  timezone      = "Europe/Paris"
  start         = "2026-01-05T09:00:00+01:00"
  rotation_type = "weekly"
  weekdays      = ["MO", "TH"]
  participants  = [data.mihari_member.alice.user_id, data.mihari_member.bob.user_id]
}

resource "mihari_notification_channel" "ops_slack" {
  name              = "ops-slack"
  type              = "slack"
  slack_webhook_url = var.slack_webhook_url
}

# Page whoever is on call right away, then everyone after 15 minutes.
resource "mihari_escalation_policy" "payments" {
  name = "Payments"

  steps = [
    {
      delay_minutes = 0
      methods       = ["push", "email"]
      channel_ids   = [mihari_notification_channel.ops_slack.id]
      targets       = [{ type = "schedule", id = mihari_on_call_schedule.primary.id }]
    },
    {
      delay_minutes = 15
      methods       = ["email"]
      targets       = [{ type = "everyone" }]
    },
  ]
}

resource "mihari_monitor" "api" {
  name                 = "Payments API"
  type                 = "http"
  target               = "https://api.example.com/health"
  interval_seconds     = 60
  expected_status_code = 200
  escalation_policy_id = mihari_escalation_policy.payments.id
}

resource "mihari_heartbeat" "nightly_billing" {
  name                 = "Nightly billing run"
  cron                 = "0 2 * * *"
  grace_seconds        = 900
  escalation_policy_id = mihari_escalation_policy.payments.id
}

resource "mihari_status_page" "public" {
  name     = "Example status"
  slug     = "example-status"
  headline = "Live status of the Example platform"
}

resource "mihari_status_page_section" "core" {
  status_page_id = mihari_status_page.public.id
  title          = "Core services"
  position       = 0
}

resource "mihari_status_page_component" "api" {
  status_page_id = mihari_status_page.public.id
  section_id     = mihari_status_page_section.core.id
  name           = "API"
  monitor_id     = mihari_monitor.api.id
}

variable "slack_webhook_url" {
  type      = string
  sensitive = true
}

output "heartbeat_ping_url" {
  value     = mihari_heartbeat.nightly_billing.ping_url
  sensitive = true
}
