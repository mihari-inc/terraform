package uptime

import (
	"context"
	"errors"
	"fmt"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// ── Monitors: /v1/uptime/monitors ──────────────────────────────────────────

// MonitorHeader is one HTTP request header. The API calls the name `key`.
type MonitorHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// PolicyRef is the resolved escalation policy embedded in MonitorConfig.
type PolicyRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MonitorConfig is the `config` object of a MonitorDetail: the probe settings
// the list endpoint (MonitorSummary) does not return.
type MonitorConfig struct {
	TimeoutMs              int64           `json:"timeoutMs"`
	Retries                int64           `json:"retries"`
	DegradedThresholdMs    int64           `json:"degradedThresholdMs"`
	FollowRedirects        bool            `json:"followRedirects"`
	RequestHeaders         []MonitorHeader `json:"requestHeaders"`
	RequestBody            *string         `json:"requestBody"`
	Keyword                *string         `json:"keyword"`
	ExpectedStatusCode     *int64          `json:"expectedStatusCode"`
	DNSRecordType          *string         `json:"dnsRecordType"`
	DNSExpectedValue       *string         `json:"dnsExpectedValue"`
	EscalationPolicy       *PolicyRef      `json:"escalationPolicy"`
	VerifySSL              bool            `json:"verifySsl"`
	SSLExpiryThresholdDays *int64          `json:"sslExpiryThresholdDays"`
	GithubRepo             *string         `json:"githubRepo"`
	DataSourceIDs          []string        `json:"dataSourceIds"`
}

// Monitor is a MonitorSummary (list) or a MonitorDetail (get/create/update).
// Config is nil on summaries. Live metrics the provider does not use
// (uptime, history, response series, events…) are not decoded.
type Monitor struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Type               string   `json:"type"`
	Method             *string  `json:"method"`
	StatusCode         *int64   `json:"statusCode"`
	Target             string   `json:"target"`
	Status             string   `json:"status"`
	IntervalSeconds    int64    `json:"intervalSeconds"`
	Regions            []string `json:"regions"`
	Team               *string  `json:"team"`
	Tags               []string `json:"tags"`
	LastCheckedAt      *string  `json:"lastCheckedAt"`
	SSLExpiresAt       *string  `json:"sslExpiresAt"`
	EscalationPolicyID *string  `json:"escalationPolicyId"`
	Paused             bool     `json:"paused"`
	CreatedAt          string   `json:"createdAt"`
	UpdatedAt          *string  `json:"updatedAt"`

	Config *MonitorConfig `json:"config"`
}

// IsPaused reports whether the monitor is paused (`paused` is defined by the
// API as `status == "paused"`; both are honoured).
func (m *Monitor) IsPaused() bool { return m.Paused || m.Status == statusPaused }

// PolicyID is the raw `escalationPolicyId`. A response without it falls back
// to the resolved `config.escalationPolicy.id`: both are null together, the
// resolved one is only null on its own for a policy outside the organization.
func (m *Monitor) PolicyID() *string {
	if m.EscalationPolicyID != nil || m.Config == nil || m.Config.EscalationPolicy == nil {
		return m.EscalationPolicyID
	}
	id := m.Config.EscalationPolicy.ID
	return &id
}

const statusPaused = "paused"

// MonitorRequest is the body of POST and PATCH. Unset fields are omitted
// (server default on create, unchanged on PATCH); client.Null clears a
// nullable field.
type MonitorRequest struct {
	Name                   client.Opt[string]          `json:"name,omitzero"`
	Type                   client.Opt[string]          `json:"type,omitzero"`
	Target                 client.Opt[string]          `json:"target,omitzero"`
	Method                 client.Opt[string]          `json:"method,omitzero"`
	ExpectedStatusCode     client.Opt[int64]           `json:"expectedStatusCode,omitzero"`
	Keyword                client.Opt[string]          `json:"keyword,omitzero"`
	RequestBody            client.Opt[string]          `json:"requestBody,omitzero"`
	RequestHeaders         client.Opt[[]MonitorHeader] `json:"requestHeaders,omitzero"`
	FollowRedirects        client.Opt[bool]            `json:"followRedirects,omitzero"`
	DNSRecordType          client.Opt[string]          `json:"dnsRecordType,omitzero"`
	DNSExpectedValue       client.Opt[string]          `json:"dnsExpectedValue,omitzero"`
	IntervalSeconds        client.Opt[int64]           `json:"intervalSeconds,omitzero"`
	TimeoutMs              client.Opt[int64]           `json:"timeoutMs,omitzero"`
	Retries                client.Opt[int64]           `json:"retries,omitzero"`
	DegradedThresholdMs    client.Opt[int64]           `json:"degradedThresholdMs,omitzero"`
	VerifySSL              client.Opt[bool]            `json:"verifySsl,omitzero"`
	SSLExpiryThresholdDays client.Opt[int64]           `json:"sslExpiryThresholdDays,omitzero"`
	Regions                client.Opt[[]string]        `json:"regions,omitzero"`
	Team                   client.Opt[string]          `json:"team,omitzero"`
	Tags                   client.Opt[[]string]        `json:"tags,omitzero"`
	EscalationPolicyID     client.Opt[string]          `json:"escalationPolicyId,omitzero"`
	GithubRepo             client.Opt[string]          `json:"githubRepo,omitzero"`
	DataSourceIDs          client.Opt[[]string]        `json:"dataSourceIds,omitzero"`
	Paused                 client.Opt[bool]            `json:"paused,omitzero"`
}

func monitorsPath(id ...string) string {
	return client.Path(append([]string{"v1", "uptime", "monitors"}, id...)...)
}

// ListMonitors returns every monitor of the organization (summaries: no config).
func ListMonitors(ctx context.Context, c *client.Client) ([]Monitor, error) {
	var out []Monitor
	if err := c.Get(ctx, monitorsPath(), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMonitor returns one monitor with its config.
func GetMonitor(ctx context.Context, c *client.Client, id string) (*Monitor, error) {
	var out Monitor
	if err := c.Get(ctx, monitorsPath(id), nil, &out); err != nil {
		return nil, err
	}
	return requireConfig(&out, "GET", monitorsPath(id))
}

// CreateMonitor creates a monitor and returns its detail.
func CreateMonitor(ctx context.Context, c *client.Client, body MonitorRequest) (*Monitor, error) {
	var out Monitor
	if err := c.Post(ctx, monitorsPath(), body, &out); err != nil {
		return nil, err
	}
	return requireConfig(&out, "POST", monitorsPath())
}

// UpdateMonitor patches a monitor and returns its detail.
func UpdateMonitor(ctx context.Context, c *client.Client, id string, body MonitorRequest) (*Monitor, error) {
	var out Monitor
	if err := c.Patch(ctx, monitorsPath(id), body, &out); err != nil {
		return nil, err
	}
	return requireConfig(&out, "PATCH", monitorsPath(id))
}

// DeleteMonitor deletes a monitor (hard delete; a 404 is returned as an
// *client.APIError).
func DeleteMonitor(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, monitorsPath(id))
}

// errMissingConfig means the API answered a monitor detail without `config`:
// mapping it would silently reset every probe setting in the state.
var errMissingConfig = errors.New("the API response has no `config` object")

func requireConfig(m *Monitor, method, path string) (*Monitor, error) {
	if m.ID == "" || m.Config == nil {
		return nil, fmt.Errorf("%s %s: %w (expected a MonitorDetail)", method, path, errMissingConfig)
	}
	return m, nil
}

// ── Heartbeats: /v1/uptime/heartbeats ──────────────────────────────────────

// Heartbeat is a HeartbeatSummary (list) or a HeartbeatDetail. Live fields
// the provider does not use (history, windows, pings…) are not decoded.
type Heartbeat struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Cron               string   `json:"cron"`
	IntervalSeconds    int64    `json:"intervalSeconds"`
	GraceSeconds       int64    `json:"graceSeconds"`
	Status             string   `json:"status"`
	LastPingAt         *string  `json:"lastPingAt"`
	NextExpectedAt     *string  `json:"nextExpectedAt"`
	Region             *string  `json:"region"`
	Team               *string  `json:"team"`
	Tags               []string `json:"tags"`
	PingURL            string   `json:"pingUrl"`
	EscalationPolicyID *string  `json:"escalationPolicyId"`
	Paused             bool     `json:"paused"`
	CreatedAt          string   `json:"createdAt"`
	UpdatedAt          *string  `json:"updatedAt"`

	// EscalationPolicy is the resolved policy (detail only).
	EscalationPolicy *PolicyRef `json:"escalationPolicy"`
}

// IsPaused reports whether the heartbeat is paused.
func (h *Heartbeat) IsPaused() bool { return h.Paused || h.Status == statusPaused }

// PolicyID is the raw `escalationPolicyId`, falling back to the resolved
// `escalationPolicy.id` (see Monitor.PolicyID).
func (h *Heartbeat) PolicyID() *string {
	if h.EscalationPolicyID != nil || h.EscalationPolicy == nil {
		return h.EscalationPolicyID
	}
	id := h.EscalationPolicy.ID
	return &id
}

// HeartbeatRequest is the body of POST and PATCH. The grace period is
// `grace` on input and `graceSeconds` on output.
type HeartbeatRequest struct {
	Name               client.Opt[string]   `json:"name,omitzero"`
	Cron               client.Opt[string]   `json:"cron,omitzero"`
	Grace              client.Opt[int64]    `json:"grace,omitzero"`
	Team               client.Opt[string]   `json:"team,omitzero"`
	Region             client.Opt[string]   `json:"region,omitzero"`
	Tags               client.Opt[[]string] `json:"tags,omitzero"`
	EscalationPolicyID client.Opt[string]   `json:"escalationPolicyId,omitzero"`
	Paused             client.Opt[bool]     `json:"paused,omitzero"`
}

func heartbeatsPath(id ...string) string {
	return client.Path(append([]string{"v1", "uptime", "heartbeats"}, id...)...)
}

// ListHeartbeats returns every heartbeat of the organization.
func ListHeartbeats(ctx context.Context, c *client.Client) ([]Heartbeat, error) {
	var out []Heartbeat
	if err := c.Get(ctx, heartbeatsPath(), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetHeartbeat returns one heartbeat.
func GetHeartbeat(ctx context.Context, c *client.Client, id string) (*Heartbeat, error) {
	var out Heartbeat
	if err := c.Get(ctx, heartbeatsPath(id), nil, &out); err != nil {
		return nil, err
	}
	return requireHeartbeat(&out, "GET", heartbeatsPath(id))
}

// CreateHeartbeat creates a heartbeat and returns its detail.
func CreateHeartbeat(ctx context.Context, c *client.Client, body HeartbeatRequest) (*Heartbeat, error) {
	var out Heartbeat
	if err := c.Post(ctx, heartbeatsPath(), body, &out); err != nil {
		return nil, err
	}
	return requireHeartbeat(&out, "POST", heartbeatsPath())
}

// UpdateHeartbeat patches a heartbeat and returns its detail.
func UpdateHeartbeat(ctx context.Context, c *client.Client, id string, body HeartbeatRequest) (*Heartbeat, error) {
	var out Heartbeat
	if err := c.Patch(ctx, heartbeatsPath(id), body, &out); err != nil {
		return nil, err
	}
	return requireHeartbeat(&out, "PATCH", heartbeatsPath(id))
}

// DeleteHeartbeat deletes a heartbeat (hard delete).
func DeleteHeartbeat(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, heartbeatsPath(id))
}

func requireHeartbeat(h *Heartbeat, method, path string) (*Heartbeat, error) {
	if h.ID == "" {
		return nil, fmt.Errorf("%s %s: the API response has no heartbeat id", method, path)
	}
	return h, nil
}
