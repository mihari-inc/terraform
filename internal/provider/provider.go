// Package provider assembles the Mihari Terraform provider from the service
// packages (internal/services/*).
package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/mihari-inc/terraform-provider-mihari/internal/framework"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/oncall"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/organization"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/statuspage"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/telemetry"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/uptime"
)

// New returns the provider factory served by main.
func New(version, commit string) func() provider.Provider {
	return framework.New(framework.Options{
		Version:     version,
		Commit:      commit,
		Resources:   Resources(),
		DataSources: DataSources(),
	})
}

// Resources lists every resource type of the provider.
func Resources() []func() resource.Resource {
	var out []func() resource.Resource
	out = append(out, uptime.Resources()...)
	out = append(out, escalation.Resources()...)
	out = append(out, oncall.Resources()...)
	out = append(out, notification.Resources()...)
	out = append(out, statuspage.Resources()...)
	out = append(out, telemetry.Resources()...)
	return out
}

// DataSources lists every data source of the provider.
func DataSources() []func() datasource.DataSource {
	var out []func() datasource.DataSource
	out = append(out, organization.DataSources()...)
	out = append(out, uptime.DataSources()...)
	out = append(out, escalation.DataSources()...)
	out = append(out, oncall.DataSources()...)
	out = append(out, notification.DataSources()...)
	out = append(out, statuspage.DataSources()...)
	out = append(out, telemetry.DataSources()...)
	return out
}
