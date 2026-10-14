# Components are imported by "<status_page_id>/<component_id>". With
# Terraform 1.5+, prefer an import block:
#
#   import {
#     to = mihari_status_page_component.api
#     id = "6f1c2a3b-4d5e-4f60-8a71-b2c3d4e5f607/3c4d5e6f-7a8b-4c9d-8e0f-1a2b3c4d5e6f"
#   }
terraform import mihari_status_page_component.api 6f1c2a3b-4d5e-4f60-8a71-b2c3d4e5f607/3c4d5e6f-7a8b-4c9d-8e0f-1a2b3c4d5e6f
