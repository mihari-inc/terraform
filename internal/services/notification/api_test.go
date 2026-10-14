package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/notification/notificationfake"
)

// recorded is one request seen by the test server.
type recorded struct {
	method string
	path   string
	query  string
	body   map[string]any
}

// newRecordingClient answers every request with status/response and records it.
func newRecordingClient(t *testing.T, status int, response string) (*client.Client, *[]recorded) {
	t.Helper()
	var seen []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := recorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading body: %v", err)
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.body); err != nil {
				t.Errorf("request body is not a JSON object: %s", raw)
			}
		}
		seen = append(seen, rec)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if _, err := io.WriteString(w, response); err != nil {
			t.Errorf("writing response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, &seen
}

const channelJSON = `{"id":"00000000-0000-4000-8000-000000000001","name":"ops","type":"slack","enabled":true,
"config":{"webhookUrl":"https://hooks.slack.com/services/T/B/x"},"createdAt":"2026-10-02T09:00:01.000Z",
"updatedAt":"2026-10-02T09:00:02.000Z"}`

func strPtr(s string) *string { return &s }

func TestCreateChannelRequest(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusCreated, channelJSON)
	ch, err := CreateChannel(context.Background(), c, CreateChannelRequest{
		Name:   "ops",
		Type:   TypeSlack,
		Config: ChannelConfig{WebhookURL: strPtr("https://hooks.slack.com/services/T/B/x")},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := (*seen)[0]
	if req.method != http.MethodPost || req.path != "/v1/notification-channels" {
		t.Fatalf("request = %s %s", req.method, req.path)
	}
	if _, ok := req.body["enabled"]; ok {
		t.Errorf("unset enabled must be omitted, body = %v", req.body)
	}
	cfg, ok := req.body["config"].(map[string]any)
	if !ok || len(cfg) != 1 || cfg["webhookUrl"] != "https://hooks.slack.com/services/T/B/x" {
		t.Errorf("config must hold exactly webhookUrl, got %v", req.body["config"])
	}
	if req.body["type"] != "slack" || req.body["name"] != "ops" {
		t.Errorf("body = %v", req.body)
	}
	if ch.ID != "00000000-0000-4000-8000-000000000001" || ch.Config.WebhookURL == nil || ch.CreatedAt == "" || !ch.Enabled {
		t.Errorf("decoded channel = %+v", ch)
	}
}

func TestCreateChannelSendsExplicitEnabled(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusCreated, channelJSON)
	_, err := CreateChannel(context.Background(), c, CreateChannelRequest{
		Name: "ops", Type: TypeEmail, Enabled: client.Value(false), Config: ChannelConfig{To: strPtr("a@example.com")},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := (*seen)[0].body
	if body["enabled"] != false {
		t.Errorf("enabled = %v, want false", body["enabled"])
	}
	if cfg, ok := body["config"].(map[string]any); !ok || len(cfg) != 1 || cfg["to"] != "a@example.com" {
		t.Errorf("config = %v", body["config"])
	}
}

func TestUpdateChannelNeverSendsType(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusOK, channelJSON)
	_, err := UpdateChannel(context.Background(), c, "00000000-0000-4000-8000-000000000001", UpdateChannelRequest{
		Name: "ops", Enabled: client.Value(true), Config: ChannelConfig{URL: strPtr("https://example.com/h")},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := (*seen)[0]
	if req.method != http.MethodPatch || req.path != "/v1/notification-channels/00000000-0000-4000-8000-000000000001" {
		t.Fatalf("request = %s %s", req.method, req.path)
	}
	if _, ok := req.body["type"]; ok {
		t.Errorf("PATCH must not carry type, body = %v", req.body)
	}
	for _, k := range []string{"name", "enabled", "config"} {
		if _, ok := req.body[k]; !ok {
			t.Errorf("PATCH must carry the full desired state, %s missing in %v", k, req.body)
		}
	}
}

func TestListChannelsQuery(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusOK, "["+channelJSON+"]")
	got, err := ListChannels(context.Background(), c, "ops slack")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "ops" {
		t.Fatalf("decoded = %+v", got)
	}
	req := (*seen)[0]
	if req.method != http.MethodGet || req.path != "/v1/notification-channels" || req.query != "name=ops+slack" {
		t.Fatalf("request = %s %s?%s", req.method, req.path, req.query)
	}

	if _, err := ListChannels(context.Background(), c, ""); err != nil {
		t.Fatal(err)
	}
	if q := (*seen)[1].query; q != "" {
		t.Errorf("an empty name must not filter, query = %q", q)
	}
}

func TestGetAndDeleteChannelErrors(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusNotFound,
		`{"statusCode":404,"message":"Notification channel x not found","error":"Not Found"}`)
	if _, err := GetChannel(context.Background(), c, "x"); !client.IsNotFound(err) {
		t.Fatalf("GetChannel error = %v, want a 404", err)
	}
	if err := DeleteChannel(context.Background(), c, "x"); !client.IsNotFound(err) {
		t.Fatalf("DeleteChannel error = %v, want a 404", err)
	}
	if (*seen)[1].method != http.MethodDelete || (*seen)[1].path != "/v1/notification-channels/x" {
		t.Fatalf("delete request = %+v", (*seen)[1])
	}
}

func TestCreateChannelBadRequest(t *testing.T) {
	c, _ := newRecordingClient(t, http.StatusBadRequest,
		`{"statusCode":400,"message":["Webhook URL must use HTTPS."],"error":"Bad Request"}`)
	_, err := CreateChannel(context.Background(), c, CreateChannelRequest{Name: "x", Type: TypeWebhook})
	if !client.IsBadRequest(err) {
		t.Fatalf("error = %v, want a 400", err)
	}
}

// TestAPIAgainstFake runs the typed calls against the independent fake: a
// json tag that disagrees with the contract fails here.
func TestAPIAgainstFake(t *testing.T) {
	f := acctest.NewFakeAPI(t, notificationfake.Register)
	c, err := client.New(client.Config{BaseURL: f.URL, Token: f.Token, MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	created, err := CreateChannel(ctx, c, CreateChannelRequest{
		Name: "hooks", Type: TypeWebhook, Enabled: client.Value(false),
		Config: ChannelConfig{URL: strPtr("https://example.com/hook")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Enabled || created.Config.URL == nil || *created.Config.URL != "https://example.com/hook" || created.CreatedAt == "" {
		t.Fatalf("created = %+v", created)
	}

	updated, err := UpdateChannel(ctx, c, created.ID, UpdateChannelRequest{
		Name: "hooks-2", Enabled: client.Value(true), Config: ChannelConfig{URL: strPtr("https://example.com/hook-2")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "hooks-2" || !updated.Enabled || *updated.Config.URL != "https://example.com/hook-2" || updated.Type != TypeWebhook {
		t.Fatalf("updated = %+v", updated)
	}

	// A config of another type is refused against the stored type.
	_, err = UpdateChannel(ctx, c, created.ID, UpdateChannelRequest{
		Name: "hooks-2", Config: ChannelConfig{WebhookURL: strPtr("https://hooks.slack.com/services/T/B/x")},
	})
	if !client.IsBadRequest(err) {
		t.Fatalf("mismatched config: %v, want a 400", err)
	}

	list, err := ListChannels(ctx, c, "hooks-2")
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
	got, err := GetChannel(ctx, c, created.ID)
	if err != nil || got.Name != "hooks-2" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if err := DeleteChannel(ctx, c, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetChannel(ctx, c, created.ID); !client.IsNotFound(err) {
		t.Fatalf("get after delete = %v, want a 404", err)
	}
}
