# A nightly job at 02:00 UTC. A run that has not pinged by 02:15 makes the
# heartbeat late; if the next night's run has not pinged by 02:15 either, the
# heartbeat is missed and the payments policy is paged.
resource "mihari_heartbeat" "nightly_billing" {
  name                 = "Nightly billing run"
  cron                 = "0 2 * * *"
  grace_seconds        = 900
  team                 = "payments"
  tags                 = ["billing", "batch"]
  escalation_policy_id = mihari_escalation_policy.payments.id
}

# A job every 15 minutes, with the default 2-minute grace period.
resource "mihari_heartbeat" "queue_sweeper" {
  name   = "Queue sweeper"
  cron   = "*/15 * * * *"
  region = "eu-west"
}

# Hand the ping URL to the job, e.g. as a Kubernetes secret, and call it at
# the end of every run:
#
#   curl -fsS -X POST "$MIHARI_PING_URL?duration=$DURATION_MS"
output "nightly_billing_ping_url" {
  value     = mihari_heartbeat.nightly_billing.ping_url
  sensitive = true
}
