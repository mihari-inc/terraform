package escalation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

const (
	testPolicyID = "11111111-1111-4111-8111-111111111111"
	testUserID   = "22222222-2222-4222-8222-222222222222"
)

const policyResponse = `{
  "id": "` + testPolicyID + `",
  "name": "Payments",
  "description": null,
  "steps": [
    {"position": 1, "delayMinutes": 15, "targets": [{"type": "everyone", "id": null, "label": "Everyone on-call"}],
     "methods": ["email"], "channelIds": []},
    {"position": 0, "delayMinutes": 0, "targets": [{"type": "user", "id": "` + testUserID + `", "label": "Ana"}],
     "methods": ["sms", "push"], "channelIds": ["33333333-3333-4333-8333-333333333333"]}
  ],
  "usedBy": {"monitors": 2, "heartbeats": 1, "alertRules": 3},
  "createdAt": "2026-10-02T09:00:00.000Z",
  "updatedAt": "2026-10-02T09:05:00.000Z"
}`

type recorded struct {
	method, path, query string
	body                []byte
}

// serve answers status/body to every request and records the last one.
func serve(t *testing.T, status int, body string) (*client.Client, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading body: %v", err)
		}
		rec.method, rec.path, rec.query, rec.body = r.Method, r.URL.Path, r.URL.RawQuery, raw
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, rec
}

func assertJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("request body is not JSON: %v (%s)", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("request body\n got: %s\nwant: %s", gb, wb)
	}
}

func TestCreateEscalationPolicy_wire(t *testing.T) {
	c, rec := serve(t, http.StatusCreated, policyResponse)
	userID := testUserID
	got, err := CreateEscalationPolicy(context.Background(), c, PolicyRequest{
		Name:        "Payments",
		Description: client.Null[string](),
		Steps: []StepInput{{
			DelayMinutes: 0,
			Targets:      []TargetInput{{Type: TargetUser, ID: &userID}, {Type: TargetEveryone}},
			Methods:      []string{},
			ChannelIDs:   []string{},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPost || rec.path != "/v1/escalation-policies" {
		t.Fatalf("request = %s %s", rec.method, rec.path)
	}
	// No `order`, no `label`, no id for everyone; empty arrays, never null.
	assertJSON(t, rec.body, `{"name":"Payments","description":null,"steps":[{"delayMinutes":0,
		"targets":[{"type":"user","id":"`+testUserID+`"},{"type":"everyone"}],"methods":[],"channelIds":[]}]}`)

	if got.ID != testPolicyID || got.Name != "Payments" || got.Description != nil {
		t.Fatalf("decoded policy = %+v", got)
	}
	if got.UsedBy != (UsedBy{Monitors: 2, Heartbeats: 1, AlertRules: 3}) {
		t.Fatalf("usedBy = %+v", got.UsedBy)
	}
	steps := got.OrderedSteps()
	if steps[0].Position != 0 || steps[1].Position != 1 || steps[0].Targets[0].Label != "Ana" {
		t.Fatalf("ordered steps = %+v", steps)
	}
	if steps[1].Targets[0].ID != nil {
		t.Fatalf("everyone target id = %v, want nil", *steps[1].Targets[0].ID)
	}
}

func TestUpdateEscalationPolicy_wire(t *testing.T) {
	c, rec := serve(t, http.StatusOK, policyResponse)
	_, err := UpdateEscalationPolicy(context.Background(), c, testPolicyID, PolicyRequest{
		Name:        "Payments",
		Description: client.Value("Primary"),
		Steps:       []StepInput{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPatch || rec.path != "/v1/escalation-policies/"+testPolicyID {
		t.Fatalf("request = %s %s", rec.method, rec.path)
	}
	assertJSON(t, rec.body, `{"name":"Payments","description":"Primary","steps":[]}`)
}

func TestUpdateEscalationPolicy_omitsUnsetDescription(t *testing.T) {
	c, rec := serve(t, http.StatusOK, policyResponse)
	if _, err := UpdateEscalationPolicy(context.Background(), c, testPolicyID, PolicyRequest{Name: "P", Steps: []StepInput{}}); err != nil {
		t.Fatal(err)
	}
	assertJSON(t, rec.body, `{"name":"P","steps":[]}`)
}

func TestListEscalationPolicies_wire(t *testing.T) {
	c, rec := serve(t, http.StatusOK, `[`+policyResponse+`]`)
	got, err := ListEscalationPolicies(context.Background(), c, "Payments · P1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodGet || rec.path != "/v1/escalation-policies" || rec.query != "name=Payments+%C2%B7+P1" {
		t.Fatalf("request = %s %s?%s", rec.method, rec.path, rec.query)
	}
	if len(got) != 1 || got[0].ID != testPolicyID {
		t.Fatalf("decoded = %+v", got)
	}

	if _, err := ListEscalationPolicies(context.Background(), c, ""); err != nil {
		t.Fatal(err)
	}
	if rec.query != "" {
		t.Fatalf("query without name = %q, want none", rec.query)
	}
}

func TestGetEscalationPolicy_wire(t *testing.T) {
	c, rec := serve(t, http.StatusOK, policyResponse)
	got, err := GetEscalationPolicy(context.Background(), c, testPolicyID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodGet || rec.path != "/v1/escalation-policies/"+testPolicyID {
		t.Fatalf("request = %s %s", rec.method, rec.path)
	}
	if got.CreatedAt != "2026-10-02T09:00:00.000Z" || got.UpdatedAt != "2026-10-02T09:05:00.000Z" {
		t.Fatalf("timestamps = %q %q", got.CreatedAt, got.UpdatedAt)
	}
}

func TestGetEscalationPolicy_notFound(t *testing.T) {
	c, _ := serve(t, http.StatusNotFound, `{"statusCode":404,"message":"Escalation policy x not found","error":"Not Found"}`)
	_, err := GetEscalationPolicy(context.Background(), c, testPolicyID)
	if !client.IsNotFound(err) {
		t.Fatalf("err = %v, want a 404", err)
	}
}

func TestCreateEscalationPolicy_validationError(t *testing.T) {
	c, _ := serve(t, http.StatusBadRequest,
		`{"statusCode":400,"message":["steps[0].targets[0].id: unknown user `+testUserID+`"],"error":"Bad Request"}`)
	_, err := CreateEscalationPolicy(context.Background(), c, PolicyRequest{Name: "P", Steps: []StepInput{}})
	var apiErr *client.APIError
	if !client.IsBadRequest(err) || !errors.As(err, &apiErr) || len(apiErr.Messages) != 1 {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteEscalationPolicy_wire(t *testing.T) {
	c, rec := serve(t, http.StatusNoContent, "")
	if err := DeleteEscalationPolicy(context.Background(), c, testPolicyID); err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodDelete || rec.path != "/v1/escalation-policies/"+testPolicyID {
		t.Fatalf("request = %s %s", rec.method, rec.path)
	}
}
