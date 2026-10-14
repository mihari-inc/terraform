// Package statuspage implements the public status page resources of the
// Mihari provider: the page itself (mihari_status_page), its sections
// (mihari_status_page_section) and its components
// (mihari_status_page_component), plus the mihari_status_page data source.
//
// Sections and components are separate resources (not nested blocks) so each
// keeps a stable server ID: moving a component between sections or reordering
// it is an in-place update that preserves its incident and maintenance links.
package statuspage

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewStatusPageResource,
		NewStatusPageSectionResource,
		NewStatusPageComponentResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewStatusPageDataSource,
	}
}
