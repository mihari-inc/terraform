package framework

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// ProviderData is what Configure hands to every resource and data source.
type ProviderData struct {
	Client *client.Client
}

// ClientFrom extracts the API client in a resource/data source Configure.
// It returns nil without a diagnostic while the provider is not configured
// yet (Terraform calls Configure early, with nil ProviderData, during
// validation) — callers keep the nil and must not use it until it is set.
func ClientFrom(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}
	data, ok := providerData.(*ProviderData)
	if !ok || data == nil || data.Client == nil {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *framework.ProviderData, got %T. This is a bug in the provider, please report it.", providerData))
		return nil
	}
	return data.Client
}
