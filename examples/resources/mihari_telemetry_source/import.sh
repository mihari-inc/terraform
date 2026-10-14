# Telemetry sources are imported by ID (a UUID). With Terraform 1.5+, prefer an
# import block:
#
#   import {
#     to = mihari_telemetry_source.api
#     id = "3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c"
#   }
#
# The API never returns an existing ingest token, so ingest_token is null after
# the import. To get one into the state, set (or change) token_rotation in a
# later apply: the token is rotated and the previous one stops working.
terraform import mihari_telemetry_source.api 3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c
