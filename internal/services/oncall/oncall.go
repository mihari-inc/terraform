// Package oncall implements the on-call schedule resource and data source
// (`/v1/on-call/schedules`).
//
// One schedule is one perpetual, gap-free rotation over an ordered list of
// participants. Escalation policies page "whoever is on call" by targeting the
// schedule's ID.
package oncall

import (
	// The schedule time zone is validated and rendered with time.LoadLocation.
	// Embedding the IANA database keeps that working on hosts without one
	// (Windows, minimal CI images): ~450 KB in the provider binary.
	_ "time/tzdata"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewOnCallScheduleResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewOnCallScheduleDataSource,
	}
}
