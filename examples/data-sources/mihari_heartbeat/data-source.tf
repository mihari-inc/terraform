# Look up a heartbeat created in the web UI by name (the lookup fails when
# several heartbeats share that name)...
data "mihari_heartbeat" "nightly_billing" {
  name = "Nightly billing run"
}

# ...or by ID.
data "mihari_heartbeat" "queue_sweeper" {
  id = "8a4e6c12-0b3f-4d59-a7e1-2c9f5b3d6e84"
}

# The ping URL embeds the heartbeat's secret token.
output "billing_job_ping_url" {
  value     = data.mihari_heartbeat.nightly_billing.ping_url
  sensitive = true
}

output "nightly_billing_last_ping" {
  value = data.mihari_heartbeat.nightly_billing.last_ping_at
}
