// Package organization implements the read-only data sources about the
// organization behind the API token: its members and the probe regions.
package organization

import (
	"context"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// DataSources lists the data sources of this package. Every test provider
// includes them (escalation targets and on-call participants are looked up
// by member email).
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewMemberDataSource,
		NewMembersDataSource,
		NewRegionsDataSource,
	}
}

// Member is one row of GET /v1/members.
type Member struct {
	ID        string  `json:"id"`
	UserID    *string `json:"userId"`
	Email     string  `json:"email"`
	Name      *string `json:"name"`
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"createdAt"`
}

// Region is one row of GET /v1/regions.
type Region struct {
	Code     string  `json:"code"`
	Label    string  `json:"label"`
	City     *string `json:"city"`
	Provider *string `json:"provider"`
	Enabled  bool    `json:"enabled"`
	Status   string  `json:"status"`
}

// ListMembers returns the organization members, optionally filtered by
// email (case-insensitive exact match, applied server-side).
func ListMembers(ctx context.Context, c *client.Client, email string) ([]Member, error) {
	q := url.Values{}
	if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
		q.Set("email", e)
	}
	var out []Member
	if err := c.Get(ctx, client.Path("v1", "members"), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListRegions returns every probe region, enabled or not.
func ListRegions(ctx context.Context, c *client.Client) ([]Region, error) {
	var out []Region
	if err := c.Get(ctx, client.Path("v1", "regions"), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
