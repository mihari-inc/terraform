# A Sentry-compatible project: point any Sentry SDK at its DSN.
#
# Destroying an application purges its issues and events: in production, add
# `lifecycle { prevent_destroy = true }`.
resource "mihari_error_application" "web" {
  name        = "web-frontend"
  platform    = "browser"
  environment = "production"
  description = "Customer-facing single-page app"
}

resource "mihari_error_application" "checkout" {
  name        = "checkout"
  platform    = "node"
  environment = "staging"

  # Sentry SDKs authenticate with the DSN; the ingest token serves the other
  # ingest routes. Changing this value rotates the token, never the DSN.
  token_rotation = "1"
}

# The DSN embeds the application's public key, which authenticates ingestion:
# treat it as a secret (it never changes and cannot be rotated).
output "web_sentry_dsn" {
  value     = mihari_error_application.web.dsn
  sensitive = true
}
