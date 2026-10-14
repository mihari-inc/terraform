---
page_title: "Upgrading to v2 of the Mihari provider"
subcategory: ""
description: |-
  Migrate from mihari-inc/mihari 1.x (retired API) to 2.x (Mihari /v1 API).
---

# Upgrading to v2 of the Mihari provider

Version 2.0.0 is a rewrite of the provider against the current Mihari API (`/v1`).

## Why a major version

Provider 1.x talked to an API that Mihari no longer serves: every call it makes now fails with `404 Not Found`,
so a 1.x configuration can neither plan nor apply. The objects it created no longer exist under the IDs stored in
your state. There is therefore nothing to "upgrade" in place: the migration consists of removing the 1.x entries from
the state, rewriting the configuration with the 2.x schema, and importing the objects that already exist in your
organization (or letting Terraform create them).

## 1. Change the version constraint

```terraform
terraform {
  required_providers {
    mihari = {
      source  = "mihari-inc/mihari"
      version = "~> 2.0"
    }
  }
}
```

Then run `terraform init -upgrade`.

## 2. Provider configuration

| 1.x | 2.x |
|---|---|
| `api_url` (required) | `api_url`, optional — defaults to `https://platform.mihari.io` (`MIHARI_API_URL`) |
| `api_token` | `api_token` (`MIHARI_API_TOKEN`) — the token now determines the organization |
| `organization_id` (`MIHARI_ORGANIZATION_ID`) | deprecated and ignored — remove it |

## 3. Remove the 1.x state entries

Provider 2.x refuses state written by 1.x with the error *"State written by mihari provider v1 cannot be
upgraded"*: silently reusing it would make Terraform forget the objects and create duplicates. Remove every
`mihari_*` entry with the CLI, which does not call the provider:

```shell
terraform state list | grep '^mihari_\|\.mihari_' | tr '\n' '\0' | xargs -0 terraform state rm
```

The addresses reach `terraform state rm` unchanged, so this also removes `for_each` instances such as
`mihari_monitor.this["api"]` and entries inside modules (`module.team["payments"].mihari_status_page.page`). To
remove one entry by hand, quote its address: `terraform state rm 'mihari_monitor.this["api"]'`.

A `removed` block does not work here: Terraform still upgrades the state of the instance it removes, which fails
with the same error. Removing an entry from the state does not delete anything in Mihari.

## 4. Rewrite the configuration

### Resources renamed or merged

| 1.x | 2.x |
|---|---|
| `mihari_policy` | [`mihari_escalation_policy`](../resources/escalation_policy) |
| `mihari_on_call_calendar` + `mihari_on_call_rotation` | [`mihari_on_call_schedule`](../resources/on_call_schedule) (one schedule per calendar/rotation pair) |
| `mihari_status_page` `sections` / `resources` | [`mihari_status_page_section`](../resources/status_page_section) and [`mihari_status_page_component`](../resources/status_page_component) |
| data source `mihari_policy` | data source [`mihari_escalation_policy`](../data-sources/escalation_policy) |

### `mihari_monitor`

| 1.x | 2.x |
|---|---|
| `type = "http_status"` | `type = "http"` (+ `expected_status_code`) |
| `type = "url_contains"` | `type = "http"` + `keyword` |
| `type = "url_not_contains"` | no equivalent |
| `type = "tcp_port"` | `type = "tcp"` with `target = "host:port"` |
| `type = "ping"` | `type = "ping"` (a TCP connection to port 443, then 80) |
| `type = "dns"` | `type = "dns"` + `dns_record_type` / `dns_expected_value` |
| `type = "playwright"` | `type = "browser"` (not executed yet) |
| `udp_port`, `smtp`, `pop3`, `imap` | no equivalent |
| `url`, `host`, `port`, `protocol` | `target` — a URL for `http`, `host:port` for `tcp`/`ssl`, a hostname for `ping`/`dns` |
| `check_interval` (minutes) | `interval_seconds` (seconds; 30 minimum, 60 on the Free plan) |
| `timeout` (seconds) | `timeout_ms` (milliseconds) |
| `headers` (map) | `request_headers` (list of `{ name, value }`, order kept) |
| `check_ssl` | `verify_ssl` (used by `ssl` monitors) |
| `is_active` | `paused` (inverted) |
| `policy_id` | `escalation_policy_id` |

### `mihari_heartbeat`

| 1.x | 2.x |
|---|---|
| `period` (minutes) | `cron` — a cron expression in UTC, e.g. `period = 5` → `cron = "*/5 * * * *"` |
| `grace_period` (minutes) | `grace_seconds` (seconds) |
| `is_active` | `paused` (inverted) |
| `policy_id` | `escalation_policy_id` |
| — | `ping_url` (new, sensitive): the URL the job calls to check in |

### `mihari_policy` → `mihari_escalation_policy`

| 1.x | 2.x |
|---|---|
| `type`, `retry_count`, `retry_delay` | removed |
| `steps[].wait_before` | `steps[].delay_minutes` |
| `steps[].call` / `sms` / `email` / `push_notification` | `steps[].methods = ["call", "sms", "email", "push"]` |
| `steps[].members[] { type = "user", id }` | `steps[].targets[] { type = "user", id = data.mihari_member.x.user_id }` |
| `steps[].members[] { type = "current_persons_on_call" }` | `steps[].targets[] { type = "schedule", id = mihari_on_call_schedule.x.id }` |
| `steps[].members[] { type = "teams" }` | no equivalent — list the users, or use `{ type = "everyone" }` |
| — | `steps[].channel_ids` (new): notification channels the step posts to |

User targets reference the **user** ID of a member, which you look up by email with the
[`mihari_member`](../data-sources/member) data source.

### `mihari_on_call_calendar` + `mihari_on_call_rotation` → `mihari_on_call_schedule`

| 1.x | 2.x |
|---|---|
| calendar `name` | `name` (suffix it when a calendar had several rotations: one schedule each) |
| rotation `start_date` + `start_hour` | `start` — an RFC 3339 instant, e.g. `"2026-01-05T09:00:00+01:00"`, plus `timezone` |
| rotation `repeat_days` (0 = Sunday … 6 = Saturday) | `rotation_type = "weekly"` + `weekdays` (`SU`, `MO`, `TU`, `WE`, `TH`, `FR`, `SA`) |
| every day, `duration = "24:00"` | `rotation_type = "daily"` |
| a fixed shift length | `rotation_type = "custom"` + `shift_minutes` |
| rotation `members[].member_id` | `participants` — **user** IDs, in rotation order |
| `description`, `is_active`, `repeat_end`, partial-day `duration`, `rrule` | removed |

Coverage is continuous: a rotation on weekdays only also covers nights and weekends — the person of the last
selected day keeps the pager until the next selected day.

### `mihari_status_page`

| 1.x | 2.x |
|---|---|
| `company_name` | `name` |
| `subdomain` | `slug` (immutable: changing it replaces the page) — and optionally `subdomain` for a vanity label |
| `password_protection_enabled` + `password` | `password_wo` + `password_wo_version` (write-only: never stored in the state; Terraform ≥ 1.11) |
| `ip_allowlist_enabled` + `ip_allowlist` | `allowed_ips` |
| `custom_domain` | not managed by the provider in 2.0 — configure custom domains in the web app |
| `sections[]` | one `mihari_status_page_section` each |
| `sections[].resources[]` | one `mihari_status_page_component` each, with `monitor_id` or `heartbeat_id` (or neither, for a manual component) |

### New in 2.x

[`mihari_notification_channel`](../resources/notification_channel), [`mihari_telemetry_source`](../resources/telemetry_source),
[`mihari_error_application`](../resources/error_application), and the data sources
[`mihari_member`](../data-sources/member), [`mihari_members`](../data-sources/members),
[`mihari_regions`](../data-sources/regions), [`mihari_heartbeat`](../data-sources/heartbeat),
[`mihari_on_call_schedule`](../data-sources/on_call_schedule), [`mihari_notification_channel`](../data-sources/notification_channel)
and [`mihari_telemetry_source`](../data-sources/telemetry_source).

## 5. Import what already exists

Objects you already configured in the Mihari web app can be adopted with `import` blocks (Terraform ≥ 1.5). The ID
of an object is the UUID in its URL in the web app:

```terraform
import {
  to = mihari_monitor.api
  id = "5b0c2c5e-0a5f-4c5e-9b6a-0d2f3f1c8e11"
}

import {
  to = mihari_status_page_component.api
  id = "<status_page_id>/<component_id>"
}
```

`terraform plan -generate-config-out=generated.tf` writes a starting configuration for the imported objects.
Run `terraform plan` until it reports no changes, then `terraform apply`.
