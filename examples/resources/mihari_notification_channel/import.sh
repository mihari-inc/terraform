# Notification channels are imported by ID (a UUID). With Terraform 1.5+,
# prefer an import block:
#
#   import {
#     to = mihari_notification_channel.ops_slack
#     id = "3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c"
#   }
terraform import mihari_notification_channel.ops_slack 3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c
