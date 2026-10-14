# Logs and traces of the API pods, shipped by an OpenTelemetry collector.
#
# Destroying a source purges every event ingested through it: in production,
# add `lifecycle { prevent_destroy = true }`.
resource "mihari_telemetry_source" "api" {
  name        = "api"
  description = "API pods (OpenTelemetry collector)"
  environment = "production"
  signals     = ["logs", "traces"]

  # Any value. Changing it rotates the ingest token in place on the next apply
  # (the previous token stops working at once). Ignored on creation.
  token_rotation = "2026-10"
}

# Prometheus remote-write from the cluster. Unset arguments take the API
# defaults: environment "production", ingestion active.
resource "mihari_telemetry_source" "cluster_metrics" {
  name    = "cluster-metrics"
  signals = ["metrics"]
}

# The ingest token is only known after creation or a rotation (null after an
# import). Hand it to the collector through a secret store; it is stored in
# the Terraform state, so use an encrypted backend.
output "api_ingest_token" {
  value     = mihari_telemetry_source.api.ingest_token
  sensitive = true
}
