# Error applications are imported by ID (a UUID). With Terraform 1.5+, prefer
# an import block:
#
#   import {
#     to = mihari_error_application.web
#     id = "8c1d2e3f-4a5b-4c6d-9e7f-0a1b2c3d4e5f"
#   }
#
# dsn and public_key are read back; ingest_token is not (null after the
# import). Set or change token_rotation later to mint a new token.
terraform import mihari_error_application.web 8c1d2e3f-4a5b-4c6d-9e7f-0a1b2c3d4e5f
