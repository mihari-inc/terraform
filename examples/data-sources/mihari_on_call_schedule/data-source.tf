# Look up a schedule created in the web UI by name (the lookup fails when
# several schedules share that name)...
data "mihari_on_call_schedule" "primary" {
  name = "Primary"
}

# ...or by ID, which never becomes ambiguous.
data "mihari_on_call_schedule" "infrastructure" {
  id = "5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01"
}

output "primary_schedule_id" {
  description = "Use it as an escalation policy step target of type \"schedule\"."
  value       = data.mihari_on_call_schedule.primary.id
}

output "primary_on_call_now" {
  description = "Who held the pager when Terraform read the schedule, and until when."
  value = {
    user_id = data.mihari_on_call_schedule.primary.current_on_call_user_id
    name    = data.mihari_on_call_schedule.primary.current_on_call_name
    until   = data.mihari_on_call_schedule.primary.next_handoff_at
  }
}
