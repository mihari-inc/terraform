# Changelog

All notable changes to the Mihari Terraform provider. Versions follow [Semantic Versioning](https://semver.org);
tags are `terraform-provider/vX.Y.Z` in the Mihari monorepo and `vX.Y.Z` on the GitHub mirror.

## 2.0.0 (unreleased)

Rewrite against the current Mihari `/v1` API. Provider 1.x called an API that no longer exists (every request answers
`404`), so 1.x state cannot be reused: follow the [upgrade guide](templates/guides/upgrade-v2.md).

BREAKING CHANGES:

* provider: `organization_id` is deprecated and ignored — the API token determines the organization. `api_url` is now
  optional and defaults to `https://platform.mihari.io`.
* resource/mihari_monitor: new schema (`target`, `interval_seconds`, `timeout_ms`, `request_headers`, `paused`,
  `escalation_policy_id`, …); monitor types are now `http`, `tcp`, `ping`, `ssl`, `dns`, `browser`.
* resource/mihari_heartbeat: schedules are cron expressions (`cron`, `grace_seconds`); new sensitive `ping_url`.
* resource/mihari_status_page: `company_name` → `name`, `subdomain` → `slug`; sections and components are separate
  resources; the password is a write-only attribute (`password_wo`, Terraform ≥ 1.11).
* resource/mihari_policy: removed, replaced by `mihari_escalation_policy`.
* resource/mihari_on_call_calendar, resource/mihari_on_call_rotation: removed, replaced by `mihari_on_call_schedule`.
* data-source/mihari_policy: removed, replaced by `mihari_escalation_policy`.
* State written by 1.x is refused with an explicit error instead of being silently dropped.

FEATURES:

* **New resources:** `mihari_escalation_policy`, `mihari_on_call_schedule`, `mihari_notification_channel`,
  `mihari_status_page_section`, `mihari_status_page_component`, `mihari_telemetry_source`, `mihari_error_application`.
* **New data sources:** `mihari_escalation_policy`, `mihari_on_call_schedule`, `mihari_notification_channel`,
  `mihari_heartbeat`, `mihari_telemetry_source`, `mihari_member`, `mihari_members`, `mihari_regions`.
* Every resource supports `terraform import` (and `import` blocks).

ENHANCEMENTS:

* Optional attributes can now be cleared (explicit `null` on update) — 1.x could never unset a field.
* Secrets are `Sensitive` (heartbeat ping URL, ingest tokens, DSNs, webhook URLs) or write-only (status page password).
* Automatic retries on rate limiting (`429`, honouring `Retry-After`) and on transient gateway errors for idempotent
  calls; actionable error messages for plan limits (`403`) and conflicts (`409`).
* `User-Agent` carries the provider and Terraform versions.

BUG FIXES:

* Creating a monitor no longer fails with "Provider produced inconsistent result after apply" on unset optional
  attributes.
* Deleting an object that was already removed outside Terraform no longer fails.
* Provider address and module path use the published namespace `mihari-inc` (1.x mixed in `mihari-io`).

## 1.0.2 (2026-04-02)

Last release of the 1.x line, built for the retired API.
