# Heartbeats are imported by ID (a UUID, visible in the web UI URL
# /heartbeats/<id>). With Terraform 1.5+, prefer an import block:
#
#   import {
#     to = mihari_heartbeat.nightly_billing
#     id = "8a4e6c12-0b3f-4d59-a7e1-2c9f5b3d6e84"
#   }
#
# The ping URL does not change on import: jobs already calling it keep working.
terraform import mihari_heartbeat.nightly_billing 8a4e6c12-0b3f-4d59-a7e1-2c9f5b3d6e84
