package notification

import (
	"context"
	"net/url"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Channel types accepted by the API (`type`).
const (
	TypeEmail   = "email"
	TypeWebhook = "webhook"
	TypeSlack   = "slack"
)

// ChannelConfig is the type-specific `config` object. The API requires
// EXACTLY the key of the channel type and rejects any other key (400):
//
//	email   → {"to": "<address>"}
//	webhook → {"url": "https://…"}
//	slack   → {"webhookUrl": "https://hooks.slack.com/…"}
//
// A PATCH that carries `config` replaces it wholesale.
type ChannelConfig struct {
	To         *string `json:"to,omitempty"`
	URL        *string `json:"url,omitempty"`
	WebhookURL *string `json:"webhookUrl,omitempty"`
}

// Channel is the view model returned by every /v1/notification-channels call.
type Channel struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Type      string        `json:"type"`
	Enabled   bool          `json:"enabled"`
	Config    ChannelConfig `json:"config"`
	CreatedAt string        `json:"createdAt"`
	UpdatedAt string        `json:"updatedAt"`
}

// CreateChannelRequest is the body of POST /v1/notification-channels.
// Enabled is omitted when unset (server default: true).
type CreateChannelRequest struct {
	Name    string           `json:"name"`
	Type    string           `json:"type"`
	Enabled client.Opt[bool] `json:"enabled,omitzero"`
	Config  ChannelConfig    `json:"config"`
}

// UpdateChannelRequest is the body of PATCH /v1/notification-channels/{id}.
//
// `type` is deliberately absent: it is immutable on /v1 (the resource
// replaces the channel instead), and the server validates `config` against
// the stored type.
type UpdateChannelRequest struct {
	Name    string           `json:"name"`
	Enabled client.Opt[bool] `json:"enabled,omitzero"`
	Config  ChannelConfig    `json:"config"`
}

func channelsPath(segments ...string) string {
	return client.Path(append([]string{"v1", "notification-channels"}, segments...)...)
}

// ListChannels returns the organization's channels (ordered by name),
// filtered by exact name server-side when name is non-empty.
func ListChannels(ctx context.Context, c *client.Client, name string) ([]Channel, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out []Channel
	if err := c.Get(ctx, channelsPath(), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetChannel returns one channel. A missing channel is an *APIError for
// which client.IsNotFound is true.
func GetChannel(ctx context.Context, c *client.Client, id string) (*Channel, error) {
	var out Channel
	if err := c.Get(ctx, channelsPath(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateChannel creates a channel (201).
func CreateChannel(ctx context.Context, c *client.Client, body CreateChannelRequest) (*Channel, error) {
	var out Channel
	if err := c.Post(ctx, channelsPath(), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateChannel patches a channel and returns its new state.
func UpdateChannel(ctx context.Context, c *client.Client, id string, body UpdateChannelRequest) (*Channel, error) {
	var out Channel
	if err := c.Patch(ctx, channelsPath(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteChannel deletes a channel (204). The platform also removes it from
// every escalation policy step that posted to it.
func DeleteChannel(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, channelsPath(id))
}
