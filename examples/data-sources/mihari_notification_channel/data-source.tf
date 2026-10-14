# Look up a channel created in the web UI by name (the lookup fails when
# several channels share that name)...
data "mihari_notification_channel" "ops_slack" {
  name = "ops-slack"
}

# ...or by ID, which never becomes ambiguous.
data "mihari_notification_channel" "oncall_inbox" {
  id = "3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c"
}

output "ops_slack_channel_id" {
  description = "Reference it from an escalation policy step's channel_ids."
  value       = data.mihari_notification_channel.ops_slack.id
}
