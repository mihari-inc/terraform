---
page_title: "Provider: Mihari"
description: |-
  Manage Mihari uptime monitoring, on-call, alerting, status pages and telemetry configuration as code.
---

# Mihari Provider

The Mihari provider manages the configuration of a [Mihari](https://mihari.io) organization through the
Mihari `/v1` API: uptime monitors and heartbeats, escalation policies, on-call schedules, notification
channels, status pages, telemetry sources and error-tracking applications.

-> **Upgrading from 1.x?** Version 2 targets the current Mihari API and is not compatible with 1.x state.
Read the [upgrade guide](guides/upgrade-v2) before changing the version constraint.

## Authentication

Every resource belongs to the organization of the API token. Create a token under
**Settings → Organization → API tokens** (owners and admins only) and pass it through the
`MIHARI_API_TOKEN` environment variable rather than in the configuration.

API tokens are organization-wide and carry no scopes: a token used by Terraform can change every object
the provider manages, including settings that are billed on the Platform plan (SMS and phone-call
escalation methods, status page password protection and IP allow-lists, fast check intervals). Store it
like any other production credential, and use [encrypted remote state](https://developer.hashicorp.com/terraform/language/state/sensitive-data):
some attributes (ingest tokens, heartbeat ping URLs, Slack webhook URLs) are secrets.

## Example Usage

```terraform
terraform {
  required_providers {
    mihari = {
      source  = "mihari-inc/mihari"
      version = "~> 2.0"
    }
  }
}

# The API token determines the organization. Prefer the MIHARI_API_TOKEN
# environment variable to keep it out of the configuration.
provider "mihari" {
  # api_url   = "https://platform.mihari.io" # default
  # api_token = var.mihari_api_token         # or MIHARI_API_TOKEN
}
```

A complete configuration — a monitor that pages an on-call rotation and shows up on a public status page:

```terraform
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
```

## Rate limiting and retries

The API allows 300 requests per minute per token. The provider retries rate-limited calls (`429`) after
the delay the API asks for, and retries idempotent calls on transient gateway errors (`502`, `503`, `504`).
Very large configurations may therefore plan more slowly than small ones, but they do not fail.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `api_token` (String, Sensitive) Organization API token (`mih_live_…`), created under **Settings → Organization → API tokens**. The token determines the organization every resource belongs to. Can also be set with the `MIHARI_API_TOKEN` environment variable.
- `api_url` (String) Base URL of the Mihari platform. Defaults to `https://platform.mihari.io`. Can also be set with the `MIHARI_API_URL` environment variable.
- `organization_id` (String, Deprecated) **Deprecated, ignored.** Kept so v1 configurations still parse: the API token determines the organization.
