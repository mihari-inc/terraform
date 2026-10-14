package notification

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestSameURL(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"https://example.com/hook", "https://example.com/hook", true},
		{"https://Example.COM/hook", "https://example.com/hook", true},
		{"HTTPS://example.com", "https://example.com/", true},
		{"https://example.com:443/hook", "https://example.com/hook", true},
		{"https://example.com/hook", "https://example.com/Hook", false},
		{"https://example.com/hook?t=1", "https://example.com/hook?t=2", false},
		{"https://example.com/hook", "https://example.org/hook", false},
		{"https://example.com:8443/hook", "https://example.com/hook", false},
		{"https://example.com/a#x", "https://example.com/a", false},
		{"https://example.com/%zz", "https://example.com/x", false},
	}
	for _, tc := range cases {
		if got := sameURL(tc.a, tc.b); got != tc.want {
			t.Errorf("sameURL(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestModelFromAPIKeepsSemanticallyEqualSpelling(t *testing.T) {
	ch := &Channel{
		ID: "id-1", Name: "ops", Type: TypeWebhook, Enabled: true, CreatedAt: "2026-10-02T09:00:00.000Z",
		Config: ChannelConfig{URL: strPtr("https://example.com/")},
	}
	prior := channelModel{URL: types.StringValue("https://EXAMPLE.com")}
	got := modelFromAPI(ch, prior)
	if got.URL.ValueString() != "https://EXAMPLE.com" {
		t.Errorf("url = %q, want the configured spelling", got.URL.ValueString())
	}
	if !got.Email.IsNull() || !got.SlackWebhookURL.IsNull() {
		t.Errorf("destinations of other types must be null: %+v", got)
	}

	// A real change wins over the prior value.
	ch.Config.URL = strPtr("https://example.com/other")
	if got := modelFromAPI(ch, prior); got.URL.ValueString() != "https://example.com/other" {
		t.Errorf("url = %q, want the API value", got.URL.ValueString())
	}

	email := &Channel{Type: TypeEmail, Config: ChannelConfig{To: strPtr("oncall@example.com")}}
	if got := modelFromAPI(email, channelModel{Email: types.StringValue("OnCall@Example.com")}); got.Email.ValueString() != "OnCall@Example.com" {
		t.Errorf("email = %q, want the configured spelling", got.Email.ValueString())
	}
	if got := modelFromAPI(email, channelModel{Email: types.StringValue("other@example.com")}); got.Email.ValueString() != "oncall@example.com" {
		t.Errorf("email = %q, want the API value", got.Email.ValueString())
	}

	// An empty string from the API is null, and stray keys are surfaced.
	stray := &Channel{Type: TypeEmail, Config: ChannelConfig{To: strPtr(""), WebhookURL: strPtr("https://hooks.slack.com/x")}}
	got = modelFromAPI(stray, channelModel{})
	if !got.Email.IsNull() || got.SlackWebhookURL.ValueString() != "https://hooks.slack.com/x" {
		t.Errorf("stray mapping = %+v", got)
	}
}

func TestConfigForSendsOnlyTheTypeKey(t *testing.T) {
	m := channelModel{
		Type:            types.StringValue(TypeSlack),
		Email:           types.StringValue("a@example.com"),
		URL:             types.StringValue("https://example.com"),
		SlackWebhookURL: types.StringValue("https://hooks.slack.com/x"),
	}
	cfg := configFor(m)
	if cfg.To != nil || cfg.URL != nil || cfg.WebhookURL == nil {
		t.Fatalf("config = %+v", cfg)
	}
	m.Type = types.StringValue(TypeEmail)
	if cfg := configFor(m); cfg.To == nil || cfg.URL != nil || cfg.WebhookURL != nil {
		t.Fatalf("config = %+v", cfg)
	}
	m.Type = types.StringValue(TypeWebhook)
	if cfg := configFor(m); cfg.To != nil || cfg.URL == nil || cfg.WebhookURL != nil {
		t.Fatalf("config = %+v", cfg)
	}
	m.Type = types.StringValue("teams")
	if cfg := configFor(m); cfg.To != nil || cfg.URL != nil || cfg.WebhookURL != nil {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestHTTPSURLProblem(t *testing.T) {
	ok := []string{"https://hooks.slack.com/services/T/B/x", "HTTPS://example.com", "https://8.8.8.8:8443/x?y=1"}
	for _, v := range ok {
		if p := httpsURLProblem(v); p != "" {
			t.Errorf("%q rejected: %s", v, p)
		}
	}
	bad := []string{"http://example.com", "ftp://example.com", "https://", "https://u:p@example.com", " https://example.com", "https://exa mple.com", "example.com/x", "%zz"}
	for _, v := range bad {
		if p := httpsURLProblem(v); p == "" {
			t.Errorf("%q accepted", v)
		}
	}
}
