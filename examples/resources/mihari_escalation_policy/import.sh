# Escalation policies are imported by ID (a UUID). With Terraform 1.5+,
# prefer an import block:
#
#   import {
#     to = mihari_escalation_policy.payments
#     id = "6f1c0d4e-3b8a-4c39-9a51-2f0e8d7c1b2a"
#   }
terraform import mihari_escalation_policy.payments 6f1c0d4e-3b8a-4c39-9a51-2f0e8d7c1b2a
