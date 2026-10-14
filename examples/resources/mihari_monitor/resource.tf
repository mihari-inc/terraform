variable "health_check_token" {
  type      = string
  sensitive = true
}

# HTTP: the JSON health endpoint must answer 200 and contain "ok", within
# 5 seconds, checked every minute. A failure pages the payments policy.
resource "mihari_monitor" "payments_api" {
  name                 = "Payments API"
  type                 = "http"
  target               = "https://api.example.com/health"
  expected_status_code = 200
  keyword              = "ok"
  timeout_ms           = 5000
  interval_seconds     = 60
  regions              = ["EU-WEST-1"]
  tags                 = ["payments", "critical"]
  escalation_policy_id = mihari_escalation_policy.payments.id

  # Sent in this order; values are sensitive.
  request_headers = [
    { name = "Accept", value = "application/json" },
    { name = "Authorization", value = "Bearer ${var.health_check_token}" },
  ]
}

# HTTP POST with a body, not following redirects.
resource "mihari_monitor" "webhook_receiver" {
  name             = "Webhook receiver"
  type             = "http"
  target           = "https://hooks.example.com/ping"
  method           = "POST"
  request_body     = jsonencode({ ping = true })
  follow_redirects = false
  team             = "integrations"
}

# TCP: the database port must accept connections. Checks run every 30 seconds
# (a billed Platform-plan feature below 60 seconds).
resource "mihari_monitor" "postgres" {
  name             = "Payments database"
  type             = "tcp"
  target           = "db.example.com:5432"
  interval_seconds = 30
  retries          = 1
}

# SSL: degraded from 30 days before the certificate expires (shown on status
# pages, but no incident and nobody paged), down once it has expired or is
# untrusted. Checked hourly.
resource "mihari_monitor" "certificate" {
  name                      = "api.example.com certificate"
  type                      = "ssl"
  target                    = "api.example.com:443"
  ssl_expiry_threshold_days = 30
  interval_seconds          = 3600
}

# DNS: the SPF record must be published.
resource "mihari_monitor" "spf" {
  name               = "SPF record"
  type               = "dns"
  target             = "example.com"
  dns_record_type    = "TXT"
  dns_expected_value = "v=spf1"
  interval_seconds   = 900
}

# Paused during a migration: the checks stop, the configuration is kept.
resource "mihari_monitor" "legacy_api" {
  name   = "Legacy API"
  type   = "http"
  target = "https://legacy.example.com/health"
  paused = true
}
