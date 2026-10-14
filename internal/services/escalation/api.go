package escalation

import (
	"context"
	"net/url"
	"sort"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Target types accepted by the API.
const (
	TargetUser     = "user"
	TargetSchedule = "schedule"
	TargetEveryone = "everyone"
)

// Notification methods accepted by the API, in the API's canonical order.
var notificationMethods = []string{"call", "sms", "email", "push"}

// Limits of the API (the provider validates them before calling it).
const (
	maxSteps        = 20
	maxTargets      = 50
	maxDelayMinutes = 10080
	maxNameLength   = 255
	maxDescLength   = 2000
)

// ── responses ──────────────────────────────────────────────────────────────

// Target is one paging target of a step, as returned by the API.
type Target struct {
	Type string `json:"type"`
	// ID is the users.id (user) or on_call_schedules.id (schedule); null for everyone.
	ID *string `json:"id"`
	// Label is resolved server-side (user name or email, schedule name, "Everyone on-call").
	Label string `json:"label"`
}

// Step is one rung of the escalation ladder, as returned by the API.
type Step struct {
	Position     int64    `json:"position"`
	DelayMinutes int64    `json:"delayMinutes"`
	Targets      []Target `json:"targets"`
	Methods      []string `json:"methods"`
	ChannelIDs   []string `json:"channelIds"`
}

// UsedBy counts the objects that page through a policy.
type UsedBy struct {
	Monitors   int64 `json:"monitors"`
	Heartbeats int64 `json:"heartbeats"`
	AlertRules int64 `json:"alertRules"`
}

// EscalationPolicy is the EscalationPolicyApiView of /v1/escalation-policies.
type EscalationPolicy struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Steps       []Step  `json:"steps"`
	UsedBy      UsedBy  `json:"usedBy"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

// OrderedSteps returns the steps sorted by position (the API already answers
// them in that order; sorting again keeps the state deterministic).
func (p *EscalationPolicy) OrderedSteps() []Step {
	out := append([]Step(nil), p.Steps...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

// ── requests ───────────────────────────────────────────────────────────────

// TargetInput is one target of a step in a create/update request. ID is
// omitted for `everyone` targets; `label` is never sent (server-resolved).
type TargetInput struct {
	Type string  `json:"type"`
	ID   *string `json:"id,omitempty"`
}

// StepInput is one step in a create/update request. There is no `order`
// key: the position of a step is its index in the array.
type StepInput struct {
	DelayMinutes int64         `json:"delayMinutes"`
	Targets      []TargetInput `json:"targets"`
	Methods      []string      `json:"methods"`
	ChannelIDs   []string      `json:"channelIds"`
}

// PolicyRequest is the body of POST and PATCH. The provider always sends the
// full desired state: every step (steps are replaced wholesale) and a null
// description when it is unset.
type PolicyRequest struct {
	Name        string             `json:"name"`
	Description client.Opt[string] `json:"description,omitzero"`
	Steps       []StepInput        `json:"steps"`
}

// ── calls ──────────────────────────────────────────────────────────────────

func policiesPath(segments ...string) string {
	return client.Path(append([]string{"v1", "escalation-policies"}, segments...)...)
}

// ListEscalationPolicies returns the policies of the organization ordered by
// name; a non-empty name filters on an exact match server-side.
func ListEscalationPolicies(ctx context.Context, c *client.Client, name string) ([]EscalationPolicy, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out []EscalationPolicy
	if err := c.Get(ctx, policiesPath(), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetEscalationPolicy reads one policy (404 → client.IsNotFound).
func GetEscalationPolicy(ctx context.Context, c *client.Client, id string) (*EscalationPolicy, error) {
	var out EscalationPolicy
	if err := c.Get(ctx, policiesPath(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateEscalationPolicy creates a policy (201).
func CreateEscalationPolicy(ctx context.Context, c *client.Client, body PolicyRequest) (*EscalationPolicy, error) {
	var out EscalationPolicy
	if err := c.Post(ctx, policiesPath(), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateEscalationPolicy patches a policy (200); the steps sent replace all
// existing steps.
func UpdateEscalationPolicy(ctx context.Context, c *client.Client, id string, body PolicyRequest) (*EscalationPolicy, error) {
	var out EscalationPolicy
	if err := c.Patch(ctx, policiesPath(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteEscalationPolicy deletes a policy (204; 404 → client.IsNotFound).
func DeleteEscalationPolicy(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, policiesPath(id))
}
