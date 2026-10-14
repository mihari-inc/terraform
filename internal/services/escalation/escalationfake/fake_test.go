package escalationfake_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
	"github.com/mihari-inc/terraform-provider-mihari/internal/services/escalation/escalationfake"
)

const (
	scheduleID = "5c4ed01e-0000-4000-8000-000000000001"
	channelA   = "c4a77e10-0000-4000-8000-00000000000a"
	channelB   = "c4a77e10-0000-4000-8000-00000000000b"
)

type policyView struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Steps       []struct {
		Position     int `json:"position"`
		DelayMinutes int `json:"delayMinutes"`
		Targets      []struct {
			Type  string  `json:"type"`
			ID    *string `json:"id"`
			Label string  `json:"label"`
		} `json:"targets"`
		Methods    []string `json:"methods"`
		ChannelIDs []string `json:"channelIds"`
	} `json:"steps"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type harness struct {
	t        *testing.T
	f        *acctest.FakeAPI
	c        *client.Client
	channels map[string]string
}

// newHarness starts a fake with the escalation routes plus stand-ins for the
// lookups other domains register (one schedule, two channels).
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, channels: map[string]string{channelA: "ops-slack", channelB: "ops-mail"}}
	h.f = acctest.NewFakeAPI(t, escalationfake.Register, func(f *acctest.FakeAPI) {
		f.RegisterLookup("on_call_schedule", func(id string) (string, bool) { return "Primary", id == scheduleID })
		f.RegisterLookup("notification_channel", func(id string) (string, bool) {
			name, ok := h.channels[id]
			return name, ok
		})
	})
	c, err := client.New(client.Config{BaseURL: h.f.URL, Token: h.f.Token, MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	h.c = c
	return h
}

func (h *harness) do(method, path, body string, out any) error {
	h.t.Helper()
	var payload any
	if body != "" {
		payload = json.RawMessage(body)
	}
	return h.c.Do(context.Background(), method, path, nil, payload, out)
}

func (h *harness) create(body string) policyView {
	h.t.Helper()
	var p policyView
	if err := h.do(http.MethodPost, "/v1/escalation-policies", body, &p); err != nil {
		h.t.Fatalf("create: %v", err)
	}
	return p
}

func expectError(t *testing.T, err error, status int, fragment string) {
	t.Helper()
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
		t.Fatalf("err = %v, want HTTP %d", err, status)
	}
	if !strings.Contains(strings.Join(apiErr.Messages, "\n"), fragment) {
		t.Fatalf("messages %q do not mention %q", apiErr.Messages, fragment)
	}
}

func TestCreateNormalizesAndResolves(t *testing.T) {
	h := newHarness(t)
	p := h.create(`{"name":"  Payments  ","description":"","steps":[
		{"delayMinutes":0,"targets":[{"type":"schedule","id":"` + scheduleID + `"},{"type":"user","id":"` + acctest.FakeOwnerUserID + `"},{"type":"everyone"}],
		 "methods":["push","email","call"],"channelIds":["` + channelB + `","` + channelA + `"]},
		{"delayMinutes":15,"targets":[{"type":"everyone","id":null}]}]}`)

	if p.Name != "Payments" || p.Description != nil || p.CreatedAt == "" || p.CreatedAt != p.UpdatedAt {
		t.Fatalf("policy = %+v", p)
	}
	if len(p.Steps) != 2 || p.Steps[0].Position != 0 || p.Steps[1].Position != 1 || p.Steps[1].DelayMinutes != 15 {
		t.Fatalf("steps = %+v", p.Steps)
	}
	var labels []string
	for _, tg := range p.Steps[0].Targets {
		labels = append(labels, tg.Label)
	}
	if !reflect.DeepEqual(labels, []string{"Primary", "Olivia Owner", "Everyone on-call"}) {
		t.Fatalf("labels = %v", labels)
	}
	if p.Steps[0].Targets[2].ID != nil {
		t.Fatalf("everyone id = %v", *p.Steps[0].Targets[2].ID)
	}
	if !reflect.DeepEqual(p.Steps[0].Methods, []string{"call", "email", "push"}) {
		t.Fatalf("methods = %v", p.Steps[0].Methods)
	}
	if !reflect.DeepEqual(p.Steps[0].ChannelIDs, []string{channelA, channelB}) {
		t.Fatalf("channelIds = %v", p.Steps[0].ChannelIDs)
	}
	if p.Steps[1].Methods == nil || p.Steps[1].ChannelIDs == nil {
		t.Fatalf("arrays must be [] not null: %+v", p.Steps[1])
	}

	// Lookups and referrers for the other domains.
	if name, ok := h.f.Lookup("escalation_policy", p.ID); !ok || name != "Payments" {
		t.Fatalf("lookup = %q, %v", name, ok)
	}
	var refs []string
	h.f.Do(func() { refs = h.f.ReferencedBy("on_call_schedule", scheduleID) })
	if !reflect.DeepEqual(refs, []string{"Payments"}) {
		t.Fatalf("referrers = %v", refs)
	}
}

func TestCreateValidation(t *testing.T) {
	h := newHarness(t)
	const unknown = "0f0f0f0f-0000-4000-8000-00000000abcd"
	step := func(s string) string { return `{"name":"x","steps":[` + s + `]}` }
	cases := []struct{ body, fragment string }{
		{`{"steps":[]}`, "name should not be null"},
		{`{"name":"   ","steps":[]}`, "name should not be empty"},
		{`{"name":"x"}`, "steps must be an array"},
		{`{"name":"x","steps":[],"color":"red"}`, "property color should not exist"},
		{step(`{"order":0,"delayMinutes":0,"targets":[{"type":"everyone"}]}`), "property steps.0.order should not exist"},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone","label":"All"}]}`), "property steps.0.targets.0.label should not exist"},
		{step(`{"targets":[{"type":"everyone"}]}`), "steps.0.delayMinutes must be an integer"},
		{step(`{"delayMinutes":10081,"targets":[{"type":"everyone"}]}`), "between 0 and 10080"},
		{step(`{"delayMinutes":0,"targets":[]}`), "steps.0.targets should not be empty"},
		{step(`{"delayMinutes":0,"targets":[{"type":"team"}]}`), "steps.0.targets.0.type must be one of"},
		{step(`{"delayMinutes":0,"targets":[{"type":"user"}]}`), "steps.0.targets.0.id is required"},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone","id":"` + unknown + `"}]}`), "must be null or absent"},
		{step(`{"delayMinutes":0,"targets":[{"type":"user","id":"nope"}]}`), "steps.0.targets.0.id must be a UUID"},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone"}],"methods":["email","email"]}`), "must be unique"},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone"}],"methods":["pager"]}`), "must be one of call, sms, email, push"},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone"}],"channelIds":["nope"]}`), "must be a UUID"},
		{step(`{"delayMinutes":0,"targets":[{"type":"user","id":"` + unknown + `"}]}`), "steps[0].targets[0].id: unknown user " + unknown},
		{step(`{"delayMinutes":0,"targets":[{"type":"user","id":"` + acctest.FakeOwnerUserID + `"},{"type":"schedule","id":"` + unknown + `"}]}`),
			"steps[0].targets[1].id: unknown on-call schedule " + unknown},
		{step(`{"delayMinutes":0,"targets":[{"type":"everyone"}],"channelIds":["` + unknown + `"]}`),
			"steps[0].channelIds[0]: unknown notification channel " + unknown},
	}
	for _, c := range cases {
		err := h.do(http.MethodPost, "/v1/escalation-policies", c.body, nil)
		expectError(t, err, http.StatusBadRequest, c.fragment)
	}
	if n := escalationfake.Count(h.f); n != 0 {
		t.Fatalf("%d policies created by invalid requests", n)
	}

	many := make([]string, 21)
	for i := range many {
		many[i] = `{"delayMinutes":0,"targets":[{"type":"everyone"}]}`
	}
	err := h.do(http.MethodPost, "/v1/escalation-policies", `{"name":"x","steps":[`+strings.Join(many, ",")+`]}`, nil)
	expectError(t, err, http.StatusBadRequest, "no more than 20 elements")
}

func TestPatchSemantics(t *testing.T) {
	h := newHarness(t)
	p := h.create(`{"name":"P","description":"keep","steps":[{"delayMinutes":5,"targets":[{"type":"everyone"}],"methods":["email"]}]}`)
	path := "/v1/escalation-policies/" + p.ID

	var got policyView
	if err := h.do(http.MethodPatch, path, `{"name":"Renamed"}`, &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed" || got.Description == nil || *got.Description != "keep" || len(got.Steps) != 1 {
		t.Fatalf("absent keys must be unchanged: %+v", got)
	}
	if got.UpdatedAt == p.UpdatedAt || got.CreatedAt != p.CreatedAt {
		t.Fatalf("timestamps: created %s→%s updated %s→%s", p.CreatedAt, got.CreatedAt, p.UpdatedAt, got.UpdatedAt)
	}

	if err := h.do(http.MethodPatch, path, `{"description":null,"steps":[]}`, &got); err != nil {
		t.Fatal(err)
	}
	if got.Description != nil || len(got.Steps) != 0 {
		t.Fatalf("null must clear and steps must be replaced: %+v", got)
	}

	expectError(t, h.do(http.MethodPatch, path, `{"name":null}`, nil), http.StatusBadRequest, "name should not be null")
	expectError(t, h.do(http.MethodPatch, path, `{"steps":null}`, nil), http.StatusBadRequest, "steps must be an array")
	expectError(t, h.do(http.MethodPatch, "/v1/escalation-policies/nope", `{}`, nil), http.StatusBadRequest, "uuid is expected")
	expectError(t, h.do(http.MethodPatch, "/v1/escalation-policies/0f0f0f0f-0000-4000-8000-00000000abcd", `{}`, nil),
		http.StatusNotFound, "not found")
}

func TestListGetDelete(t *testing.T) {
	h := newHarness(t)
	b := h.create(`{"name":"B","steps":[]}`)
	h.create(`{"name":"A","steps":[]}`)
	h.create(`{"name":"B","steps":[]}`)

	var all []policyView
	if err := h.do(http.MethodGet, "/v1/escalation-policies", "", &all); err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].Name != "A" || all[1].Name != "B" {
		t.Fatalf("list = %+v", all)
	}
	var named []policyView
	if err := h.c.Get(context.Background(), "/v1/escalation-policies", map[string][]string{"name": {"B"}}, &named); err != nil {
		t.Fatal(err)
	}
	if len(named) != 2 {
		t.Fatalf("?name=B = %d policies, want 2", len(named))
	}

	path := "/v1/escalation-policies/" + b.ID
	var one policyView
	if err := h.do(http.MethodGet, path, "", &one); err != nil || one.ID != b.ID {
		t.Fatalf("get = %+v, %v", one, err)
	}
	if err := h.do(http.MethodDelete, path, "", nil); err != nil {
		t.Fatal(err)
	}
	expectError(t, h.do(http.MethodGet, path, "", nil), http.StatusNotFound, "not found")
	expectError(t, h.do(http.MethodDelete, path, "", nil), http.StatusNotFound, "not found")
	expectError(t, h.do(http.MethodGet, "/v1/escalation-policies/nope", "", nil), http.StatusBadRequest, "uuid is expected")
}

func TestFreePlan(t *testing.T) {
	h := newHarness(t)
	escalationfake.SetPlan(h.f, escalationfake.PlanFree)
	sms := `{"name":"P","steps":[{"delayMinutes":0,"targets":[{"type":"everyone"}],"methods":["sms"]}]}`
	expectError(t, h.do(http.MethodPost, "/v1/escalation-policies", sms, nil), http.StatusForbidden, "Platform feature")

	p := h.create(`{"name":"P","steps":[{"delayMinutes":0,"targets":[{"type":"everyone"}],"methods":["email"]}]}`)
	expectError(t, h.do(http.MethodPost, "/v1/escalation-policies", `{"name":"Q","steps":[]}`, nil),
		http.StatusForbidden, "limit (1) on the Free plan")
	expectError(t, h.do(http.MethodPatch, "/v1/escalation-policies/"+p.ID, sms, nil), http.StatusForbidden, "Platform feature")

	// A paid method the policy already carries (set while on Platform) is grandfathered.
	escalationfake.SetPlan(h.f, escalationfake.PlanPlatform)
	if err := h.do(http.MethodPatch, "/v1/escalation-policies/"+p.ID, sms, nil); err != nil {
		t.Fatal(err)
	}
	escalationfake.SetPlan(h.f, escalationfake.PlanFree)
	if err := h.do(http.MethodPatch, "/v1/escalation-policies/"+p.ID, sms, nil); err != nil {
		t.Fatalf("grandfathered sms refused: %v", err)
	}
}

func TestServerSideCascades(t *testing.T) {
	h := newHarness(t)
	p := h.create(`{"name":"P","steps":[{"delayMinutes":0,"channelIds":["` + channelA + `","` + channelB + `"],
		"targets":[{"type":"user","id":"` + acctest.FakeOwnerUserID + `"},{"type":"user","id":"` + acctest.FakeResponderID + `"}]}]}`)

	h.f.Do(func() {
		delete(h.channels, channelB)
		members := h.f.Members[:0:0]
		for _, m := range h.f.Members {
			if m.Email != acctest.FakeResponderEmail {
				members = append(members, m)
			}
		}
		h.f.Members = members
	})

	var got policyView
	if err := h.do(http.MethodGet, "/v1/escalation-policies/"+p.ID, "", &got); err != nil {
		t.Fatal(err)
	}
	st := got.Steps[0]
	if !reflect.DeepEqual(st.ChannelIDs, []string{channelA}) || len(st.Targets) != 1 || *st.Targets[0].ID != acctest.FakeOwnerUserID {
		t.Fatalf("after offboarding and channel deletion: %+v", st)
	}
}
