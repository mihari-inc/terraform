package statuspage

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// idValue maps an ID returned by the API, keeping the configured spelling
// when it only differs by case (the API accepts upper-case UUIDs and answers
// lower-case ones), so a reference never fights the configuration.
func idValue(known types.String, api string) types.String {
	if !known.IsNull() && !known.IsUnknown() && strings.EqualFold(known.ValueString(), api) {
		return known
	}
	return types.StringValue(api)
}

// nullableIDValue is idValue for a nullable reference.
func nullableIDValue(known types.String, api *string) types.String {
	if api == nil || *api == "" {
		return types.StringNull()
	}
	return idValue(known, *api)
}
