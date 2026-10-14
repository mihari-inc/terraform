# Look up a monitor created in the web UI by name (the lookup fails when
# several monitors share that name)...
data "mihari_monitor" "website" {
  name = "Website"
}

# ...or by ID, which never becomes ambiguous.
data "mihari_monitor" "payments_api" {
  id = "3d8f2a61-5c0e-4b7a-9f13-6e2b1c4d5a70"
}

output "website_status" {
  description = "up, degraded, recovering, down, paused or maintenance."
  value       = data.mihari_monitor.website.status
}

output "website_checked_from" {
  value = data.mihari_monitor.website.regions
}
