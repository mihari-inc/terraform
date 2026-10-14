package framework

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// AddAPIError turns an API failure into an actionable diagnostic.
// action reads like "create monitor" / "read escalation policy".
func AddAPIError(diags *diag.Diagnostics, action string, err error) {
	summary := "Unable to " + action
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		diags.AddError(summary, err.Error())
		return
	}

	reason := strings.Join(apiErr.Messages, "\n")
	if reason == "" {
		reason = strings.TrimSpace(apiErr.Body)
	}
	detail := fmt.Sprintf("The Mihari API answered HTTP %d to %s %s:\n\n%s", apiErr.StatusCode, apiErr.Method, apiErr.Path, reason)

	switch apiErr.StatusCode {
	case http.StatusUnauthorized:
		detail += "\n\nCheck api_token (or MIHARI_API_TOKEN): the token is missing, revoked or mistyped."
	case http.StatusForbidden:
		detail += "\n\nThis is a plan limit or a Platform-only feature for this organization. " +
			"Upgrade under Settings → Organization → Billing, or remove the setting."
	case http.StatusConflict:
		detail += "\n\nThe object conflicts with an existing one (a unique value is already taken, " +
			"or another object still references it)."
	case http.StatusTooManyRequests:
		detail += "\n\nThe API token exceeded its rate limit even after retries. Reduce -parallelism or retry later."
	}
	diags.AddError(summary, detail)
}
