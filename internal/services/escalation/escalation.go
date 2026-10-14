// Package escalation implements the escalation policy resource and data
// source (`/v1/escalation-policies`): the ladder of steps Mihari pages when a
// monitor, heartbeat or telemetry alert rule attached to the policy fails.
package escalation

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewEscalationPolicyResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewEscalationPolicyDataSource,
	}
}
