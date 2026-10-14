# Every monitor tagged "payments" (filters combine).
data "mihari_monitors" "payments" {
  tag = "payments"
}

# Monitors currently paused.
data "mihari_monitors" "paused" {
  paused = true
}

# HTTP monitors whose name contains "api" (case-insensitive).
data "mihari_monitors" "apis" {
  type = "http"
  name = "api"
}

output "payments_monitors_down" {
  value = [for m in data.mihari_monitors.payments.monitors : m.name if m.status == "down"]
}

output "paused_monitor_ids" {
  value = data.mihari_monitors.paused.monitors[*].id
}
