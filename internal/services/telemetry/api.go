package telemetry

import (
	"context"
	"net/url"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Kind selects one of the two products backed by the same platform object
// (a "data source"): telemetry sources and error-tracking applications. Each
// kind has its own route prefix and the API scopes every lookup to it, so an
// ID of the other kind answers 404.
type Kind struct {
	// Label names the object in diagnostics ("telemetry source").
	Label string
	base  []string
}

var (
	// KindTelemetry is /v1/telemetry/sources.
	KindTelemetry = Kind{Label: "telemetry source", base: []string{"v1", "telemetry", "sources"}}
	// KindErrorApp is /v1/errors/applications.
	KindErrorApp = Kind{Label: "error application", base: []string{"v1", "errors", "applications"}}
)

func (k Kind) path(extra ...string) string {
	segments := make([]string, 0, len(k.base)+len(extra))
	segments = append(segments, k.base...)
	segments = append(segments, extra...)
	return client.Path(segments...)
}

// Source is the API view of a telemetry source or an error application.
type Source struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	Environment string  `json:"environment"`
	// Signals are returned in enum order (logs, metrics, traces, errors).
	Signals []string `json:"signals"`
	// Protocols are derived from Signals by the server.
	Protocols []string `json:"protocols"`
	// Platform is only meaningful for error applications.
	Platform    *string `json:"platform"`
	Paused      bool    `json:"paused"`
	TokenPrefix string  `json:"tokenPrefix"`
	PublicKey   string  `json:"publicKey"`
	// DSN is set for error applications, null for telemetry sources.
	DSN         *string `json:"dsn"`
	LastEventAt *string `json:"lastEventAt"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
	// IngestToken is the plaintext ingest token, present ONLY in the answers
	// of create and rotate-token (the platform stores a hash).
	IngestToken *string `json:"ingestToken,omitempty"`
}

// SourceRequest is the body of create and PATCH. Unset fields are omitted
// (PATCH: unchanged; create: server default); client.Null clears a nullable
// field. Signals is telemetry-only, Platform error-application-only.
type SourceRequest struct {
	Name        client.Opt[string]   `json:"name,omitzero"`
	Description client.Opt[string]   `json:"description,omitzero"`
	Environment client.Opt[string]   `json:"environment,omitzero"`
	Signals     client.Opt[[]string] `json:"signals,omitzero"`
	Platform    client.Opt[string]   `json:"platform,omitzero"`
	Paused      client.Opt[bool]     `json:"paused,omitzero"`
}

// ListSources lists the sources of kind, filtered server-side by name when
// name is not empty (callers still compare names themselves).
func ListSources(ctx context.Context, c *client.Client, kind Kind, name string) ([]Source, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out []Source
	if err := c.Get(ctx, kind.path(), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSource reads one source of kind (404 when missing or of the other kind).
func GetSource(ctx context.Context, c *client.Client, kind Kind, id string) (*Source, error) {
	var out Source
	if err := c.Get(ctx, kind.path(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSource creates a source; the answer carries the ingest token.
func CreateSource(ctx context.Context, c *client.Client, kind Kind, body SourceRequest) (*Source, error) {
	var out Source
	if err := c.Post(ctx, kind.path(), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSource patches a source (no token in the answer).
func UpdateSource(ctx context.Context, c *client.Client, kind Kind, id string, body SourceRequest) (*Source, error) {
	var out Source
	if err := c.Patch(ctx, kind.path(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RotateSourceToken mints a new ingest token (the old one stops working); the
// answer carries it. The public key, and so the DSN, never change.
func RotateSourceToken(ctx context.Context, c *client.Client, kind Kind, id string) (*Source, error) {
	var out Source
	if err := c.Post(ctx, kind.path(id, "rotate-token"), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSource deletes a source (its ingested data is purged asynchronously).
func DeleteSource(ctx context.Context, c *client.Client, kind Kind, id string) error {
	return c.Delete(ctx, kind.path(id))
}
