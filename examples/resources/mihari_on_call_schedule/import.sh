# On-call schedules are imported by ID (a UUID, visible in the web UI URL
# /on-call/<id>). With Terraform 1.5+, prefer an import block:
#
#   import {
#     to = mihari_on_call_schedule.payments_primary
#     id = "5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01"
#   }
#
# The import writes `start` in the schedule's time zone; a configuration that
# spells the same instant with another offset plans one no-op update.
terraform import mihari_on_call_schedule.payments_primary 5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01
