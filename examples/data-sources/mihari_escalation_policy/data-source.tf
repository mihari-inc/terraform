# Look up a policy created in the web UI by name (the lookup fails when
# several policies share that name)...
data "mihari_escalation_policy" "payments" {
  name = "Payments"
}

# ...or by ID, which never becomes ambiguous.
data "mihari_escalation_policy" "infra" {
  id = "6f1c0d4e-3b8a-4c39-9a51-2f0e8d7c1b2a"
}

output "payments_policy_id" {
  description = "Reference it from a monitor or heartbeat escalation_policy_id."
  value       = data.mihari_escalation_policy.payments.id
}

output "payments_first_step_targets" {
  value = [for t in data.mihari_escalation_policy.payments.steps[0].targets : t.label]
}
