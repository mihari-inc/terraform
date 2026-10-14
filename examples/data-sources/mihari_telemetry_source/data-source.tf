# Look up a source created in the web UI by its exact name (the lookup fails
# when several sources share that name)...
data "mihari_telemetry_source" "api" {
  name = "api"
}

# ...or by ID, which never becomes ambiguous.
data "mihari_telemetry_source" "cluster_metrics" {
  id = "3f2a6c1e-8b4d-4e0a-9c57-1d2e3f4a5b6c"
}

# The ingest token is not exposed by the data source: only the resource that
# creates or rotates it ever sees it.
output "api_protocols" {
  description = "Ingest protocols enabled by the source's signals."
  value       = data.mihari_telemetry_source.api.protocols
}

output "cluster_metrics_source_id" {
  description = "Reference it from a monitor's data_source_ids."
  value       = data.mihari_telemetry_source.cluster_metrics.id
}
