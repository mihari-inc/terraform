# Monitors are imported by ID (a UUID, visible in the web UI URL
# /monitors/<id>). With Terraform 1.5+, prefer an import block:
#
#   import {
#     to = mihari_monitor.payments_api
#     id = "3d8f2a61-5c0e-4b7a-9f13-6e2b1c4d5a70"
#   }
#
# Monitors created in the web UI may carry settings the configuration does not
# write (for example `method = "GET"` or default request headers): the first
# plan after the import clears them.
terraform import mihari_monitor.payments_api 3d8f2a61-5c0e-4b7a-9f13-6e2b1c4d5a70
