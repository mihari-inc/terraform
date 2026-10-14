# Escalation targets reference user accounts: use the member's user_id, not
# the membership id.
data "mihari_member" "ana" {
  email = "ana@example.com"
}

data "mihari_on_call_schedule" "primary" {
  name = "Primary"
}

data "mihari_notification_channel" "ops_slack" {
  name = "ops-slack"
}

resource "mihari_escalation_policy" "payments" {
  name        = "Payments"
  description = "Primary on-call first, then Ana, then everyone."

  # Steps run once, in this order. Each delay counts from the previous step.
  steps = [
    {
      # Right away: whoever is on call, by push and email, plus the Slack channel.
      methods     = ["push", "email"]
      channel_ids = [data.mihari_notification_channel.ops_slack.id]
      targets = [
        { type = "schedule", id = data.mihari_on_call_schedule.primary.id },
      ]
    },
    {
      # 15 minutes later: call and text Ana. call/sms need the Platform plan
      # and are billed per responder they can reach.
      delay_minutes = 15
      methods       = ["call", "sms"]
      targets = [
        { type = "user", id = data.mihari_member.ana.user_id },
      ]
    },
    {
      # 30 minutes after that: email every active owner, admin and responder.
      delay_minutes = 30
      methods       = ["email"]
      targets       = [{ type = "everyone" }]
    },
  ]
}

# Attach the policy with escalation_policy_id on mihari_monitor and
# mihari_heartbeat resources:
#
#   escalation_policy_id = mihari_escalation_policy.payments.id
