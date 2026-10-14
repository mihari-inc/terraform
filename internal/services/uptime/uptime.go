// Package uptime implements the uptime monitoring resources and data sources:
// HTTP/TCP/ping/SSL/DNS monitors (`/v1/uptime/monitors`) and cron heartbeats
// (`/v1/uptime/heartbeats`).
package uptime

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewMonitorResource,
		NewHeartbeatResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewMonitorDataSource,
		NewMonitorsDataSource,
		NewHeartbeatDataSource,
	}
}
