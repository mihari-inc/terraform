// Package telemetry implements the telemetry configuration objects of the
// Mihari provider — mihari_telemetry_source (logs, metrics and traces
// ingestion) and mihari_error_application (Sentry-compatible error
// tracking) — plus the mihari_telemetry_source data source.
//
// Both resources map to the same platform object (a "data source") reached
// through two route prefixes with a fixed kind (CONTRACT §8).
package telemetry

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewTelemetrySourceResource,
		NewErrorApplicationResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewTelemetrySourceDataSource,
	}
}
