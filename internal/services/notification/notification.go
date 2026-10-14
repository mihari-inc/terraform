// Package notification implements the notification channels of an
// organization (`/v1/notification-channels`): the email addresses, webhooks
// and Slack incoming webhooks that escalation policy steps post alerts to.
//
// Types:
//   - resource    mihari_notification_channel
//   - data source mihari_notification_channel
package notification

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources lists the resources of this package.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewNotificationChannelResource,
	}
}

// DataSources lists the data sources of this package.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewNotificationChannelDataSource,
	}
}
