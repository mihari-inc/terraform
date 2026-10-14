package acctest

import (
	"net/http"
	"sort"
	"strings"
)

// Seeded organization of every fake.
const (
	FakeOwnerEmail     = "owner@mihari.test"
	FakeOwnerUserID    = "00000000-0000-4000-9000-000000000001"
	FakeResponderEmail = "responder@mihari.test"
	FakeResponderID    = "00000000-0000-4000-9000-000000000002"
	FakeInvitedEmail   = "invited@mihari.test"
)

// FakeMember mirrors one row of GET /v1/members.
type FakeMember struct {
	ID        string  `json:"id"`
	UserID    *string `json:"userId"`
	Email     string  `json:"email"`
	Name      *string `json:"name"`
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"createdAt"`
}

// FakeRegion mirrors one row of GET /v1/regions.
type FakeRegion struct {
	Code     string  `json:"code"`
	Label    string  `json:"label"`
	City     *string `json:"city"`
	Provider *string `json:"provider"`
	Enabled  bool    `json:"enabled"`
	Status   string  `json:"status"`
}

func strPtr(s string) *string { return &s }

func (f *FakeAPI) seedOrganization() {
	f.Members = []FakeMember{
		{ID: "00000000-0000-4000-a000-000000000001", UserID: strPtr(FakeOwnerUserID), Email: FakeOwnerEmail, Name: strPtr("Olivia Owner"), Role: "owner", Status: "active", CreatedAt: "2026-01-01T00:00:00.000Z"},
		{ID: "00000000-0000-4000-a000-000000000002", UserID: strPtr(FakeResponderID), Email: FakeResponderEmail, Name: strPtr("Rémi Responder"), Role: "responder", Status: "active", CreatedAt: "2026-01-02T00:00:00.000Z"},
		{ID: "00000000-0000-4000-a000-000000000003", UserID: nil, Email: FakeInvitedEmail, Name: nil, Role: "responder", Status: "invited", CreatedAt: "2026-01-03T00:00:00.000Z"},
	}
	f.Regions = []FakeRegion{
		{Code: "EU-WEST-1", Label: "Europe (Paris)", City: strPtr("Paris"), Provider: strPtr("aws"), Enabled: true, Status: "online"},
		{Code: "US-EAST-1", Label: "US East (Virginia)", City: strPtr("Ashburn"), Provider: strPtr("aws"), Enabled: false, Status: "disabled"},
	}
}

// ActiveUser returns the display name of the active member whose user id is
// userID — the platform's rule for escalation targets and on-call participants.
func (f *FakeAPI) ActiveUser(userID string) (string, bool) {
	for _, m := range f.Members {
		if m.Status == "active" && m.UserID != nil && *m.UserID == userID {
			if m.Name != nil {
				return *m.Name, true
			}
			return m.Email, true
		}
	}
	return "", false
}

// RegionEnabled reports whether code is a known, enabled probe region.
func (f *FakeAPI) RegionEnabled(code string) bool {
	for _, r := range f.Regions {
		if r.Code == code {
			return r.Enabled
		}
	}
	return false
}

func registerOrganization(f *FakeAPI) {
	f.RegisterLookup("user", f.ActiveUser)

	f.Handle("GET /v1/members", func(w http.ResponseWriter, r *http.Request) {
		email := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("email")))
		out := []FakeMember{}
		for _, m := range f.Members {
			if email == "" || m.Email == email {
				out = append(out, m)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
		WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("GET /v1/regions", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, f.Regions)
	})
}
