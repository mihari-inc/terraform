# The incoming webhook URL is the credential of the Slack channel: pass it in
# as a sensitive variable (or from a secret store), never as a literal.
variable "slack_webhook_url" {
  type      = string
  sensitive = true
}

resource "mihari_notification_channel" "ops_slack" {
  name              = "ops-slack"
  type              = "slack"
  slack_webhook_url = var.slack_webhook_url
}

resource "mihari_notification_channel" "oncall_inbox" {
  name  = "on-call inbox"
  type  = "email"
  email = "oncall@example.com"
}

# A webhook receives a JSON POST per alert. It must be a public https:// URL:
# the platform refuses private, loopback and link-local addresses.
resource "mihari_notification_channel" "incident_bot" {
  name    = "incident-bot"
  type    = "webhook"
  url     = "https://hooks.example.com/mihari"
  enabled = false # linked to escalation steps, but skipped until enabled
}
