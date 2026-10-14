# Status pages are imported by ID (a UUID, visible in the web UI URL
# /status-pages/<id>). With Terraform 1.5+, prefer an import block:
#
#   import {
#     to = mihari_status_page.public
#     id = "6f1c2a3b-4d5e-4f60-8a71-b2c3d4e5f607"
#   }
#
# The password is write-only and never read back: when the configuration sets
# password_wo and password_wo_version, the first apply after the import sends
# that password (and signs current visitors out).
terraform import mihari_status_page.public 6f1c2a3b-4d5e-4f60-8a71-b2c3d4e5f607
