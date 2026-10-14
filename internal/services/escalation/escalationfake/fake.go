// Package escalationfake mirrors the `/v1/escalation-policies` API (contract
// §4) inside acctest.FakeAPI.
//
// It is an independent reading of the contract: it does not import the
// escalation package, so a wire mistake in the provider (a json tag, a field
// the provider forgets to send, a key it must not send) fails the tests.
// Request bodies are parsed strictly: unknown keys — including the `order` of
// a step and the `label` of a target, which /v1 does not accept — answer 400.
package escalationfake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	stateKey = "escalation"

	// PlanPlatform and PlanFree are the organization plans the fake knows.
	PlanPlatform = "platform"
	PlanFree     = "free"

	maxSteps    = 20
	maxTargets  = 50
	maxDelay    = 10080
	maxName     = 255
	maxDesc     = 2000
	freeQuota   = 1
	everyoneLbl = "Everyone on-call"
)

var methodOrder = map[string]int{"call": 0, "sms": 1, "email": 2, "push": 3}

// ── stored objects (also the response shapes) ─────────────────────────────

type target struct {
	Type  string  `json:"type"`
	ID    *string `json:"id"`
	Label string  `json:"label"`
}

type step struct {
	Position     int      `json:"position"`
	DelayMinutes int      `json:"delayMinutes"`
	Targets      []target `json:"targets"`
	Methods      []string `json:"methods"`
	ChannelIDs   []string `json:"channelIds"`
}

type usedBy struct {
	Monitors   int `json:"monitors"`
	Heartbeats int `json:"heartbeats"`
	AlertRules int `json:"alertRules"`
}

type policy struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Steps       []step  `json:"steps"`
	UsedBy      usedBy  `json:"usedBy"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

type store struct {
	plan     string
	policies map[string]*policy
}

func getStore(f *acctest.FakeAPI) *store {
	return acctest.State(f, stateKey, func() *store {
		return &store{plan: PlanPlatform, policies: map[string]*policy{}}
	})
}

// SetPlan switches the fake organization's plan (default PlanPlatform):
// the Free plan allows one policy and refuses the `sms`/`call` methods (403).
func SetPlan(f *acctest.FakeAPI, plan string) {
	f.Do(func() { getStore(f).plan = plan })
}

// Count returns how many policies the fake holds (for destroy checks).
func Count(f *acctest.FakeAPI) int {
	n := 0
	f.Do(func() { n = len(getStore(f).policies) })
	return n
}

// Register installs the routes, the "escalation_policy" lookup and the
// referrer that reports the policies targeting an on-call schedule.
func Register(f *acctest.FakeAPI) {
	f.RegisterLookup("escalation_policy", func(id string) (string, bool) {
		p, ok := getStore(f).policies[id]
		if !ok {
			return "", false
		}
		return p.Name, true
	})
	f.RegisterReferrer(func(kind, id string) []string {
		if kind != "on_call_schedule" {
			return nil
		}
		var names []string
		for _, p := range getStore(f).policies {
			if targetsSchedule(p, id) {
				names = append(names, p.Name)
			}
		}
		return names
	})

	f.Handle("GET /v1/escalation-policies", func(w http.ResponseWriter, r *http.Request) {
		s := getStore(f)
		scrub(f, s)
		name, filtered := r.URL.Query()["name"]
		out := []policy{}
		for _, p := range s.policies {
			if filtered && p.Name != name[0] {
				continue
			}
			out = append(out, *p)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Name != out[j].Name {
				return out[i].Name < out[j].Name
			}
			return out[i].ID < out[j].ID
		})
		acctest.WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("POST /v1/escalation-policies", func(w http.ResponseWriter, r *http.Request) {
		s := getStore(f)
		if s.plan == PlanFree && len(s.policies) >= freeQuota {
			acctest.WriteError(w, http.StatusForbidden, fmt.Sprintf(
				"You've reached your Escalation policies limit (%d) on the Free plan. Upgrade to Platform to add more.", freeQuota))
			return
		}
		in, ok := decodeBody(w, r, true)
		if !ok {
			return
		}
		steps, status, msgs := buildSteps(f, s, in.steps, nil)
		if status != 0 {
			acctest.WriteError(w, status, msgs...)
			return
		}
		now := f.Now()
		p := &policy{ID: f.NewID(), Name: *in.name, Description: in.description, Steps: steps, CreatedAt: now, UpdatedAt: now}
		s.policies[p.ID] = p
		acctest.WriteJSON(w, http.StatusCreated, p)
	})

	f.Handle("GET /v1/escalation-policies/{id}", func(w http.ResponseWriter, r *http.Request) {
		s := getStore(f)
		scrub(f, s)
		p, ok := findPolicy(w, r, s)
		if !ok {
			return
		}
		acctest.WriteJSON(w, http.StatusOK, p)
	})

	f.Handle("PATCH /v1/escalation-policies/{id}", func(w http.ResponseWriter, r *http.Request) {
		s := getStore(f)
		scrub(f, s)
		p, ok := findPolicy(w, r, s)
		if !ok {
			return
		}
		in, ok := decodeBody(w, r, false)
		if !ok {
			return
		}
		next := *p
		if in.name != nil {
			next.Name = *in.name
		}
		if in.descriptionSet {
			next.Description = in.description
		}
		if in.stepsSet {
			steps, status, msgs := buildSteps(f, s, in.steps, p)
			if status != 0 {
				acctest.WriteError(w, status, msgs...)
				return
			}
			next.Steps = steps
		}
		next.UpdatedAt = f.Now() // bumped on every write, steps-only included
		s.policies[p.ID] = &next
		acctest.WriteJSON(w, http.StatusOK, next)
	})

	f.Handle("DELETE /v1/escalation-policies/{id}", func(w http.ResponseWriter, r *http.Request) {
		s := getStore(f)
		p, ok := findPolicy(w, r, s)
		if !ok {
			return
		}
		delete(s.policies, p.ID)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	})
}

func findPolicy(w http.ResponseWriter, r *http.Request, s *store) (*policy, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return nil, false
	}
	p, ok := s.policies[id]
	if !ok {
		acctest.NotFound(w, "Escalation policy", id)
		return nil, false
	}
	return p, true
}

func targetsSchedule(p *policy, scheduleID string) bool {
	for _, st := range p.Steps {
		for _, t := range st.Targets {
			if t.Type == "schedule" && t.ID != nil && *t.ID == scheduleID {
				return true
			}
		}
	}
	return false
}

// scrub mirrors the platform's server-side cascades: a member who left the
// organization is removed from every step (MemberOffboardingService), and a
// deleted notification channel disappears from the steps (join rows cascade).
func scrub(f *acctest.FakeAPI, s *store) {
	for _, p := range s.policies {
		for i := range p.Steps {
			st := &p.Steps[i]
			targets := make([]target, 0, len(st.Targets))
			for _, t := range st.Targets {
				if t.Type == "user" && t.ID != nil {
					if _, ok := f.Lookup("user", *t.ID); !ok {
						continue
					}
				}
				targets = append(targets, t)
			}
			st.Targets = targets
			channels := make([]string, 0, len(st.ChannelIDs))
			for _, id := range st.ChannelIDs {
				if _, ok := f.Lookup("notification_channel", id); ok {
					channels = append(channels, id)
				}
			}
			st.ChannelIDs = channels
		}
	}
}

// ── request parsing ────────────────────────────────────────────────────────

type targetIn struct {
	typ string
	id  *string
}

type stepIn struct {
	delay      int
	targets    []targetIn
	methods    []string
	channelIDs []string
}

type policyIn struct {
	name           *string
	descriptionSet bool
	description    *string
	stepsSet       bool
	steps          []stepIn
}

// decodeBody parses a create (create=true) or PATCH body; on failure it has
// answered 400 with every validation message.
func decodeBody(w http.ResponseWriter, r *http.Request, create bool) (policyIn, bool) {
	var raw json.RawMessage
	if !acctest.ReadJSON(w, r, &raw) {
		return policyIn{}, false
	}
	v := &validation{}
	in := v.policy(raw, create)
	if len(v.msgs) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, v.msgs...)
		return policyIn{}, false
	}
	return in, true
}

type validation struct{ msgs []string }

func (v *validation) addf(format string, args ...any) {
	v.msgs = append(v.msgs, fmt.Sprintf(format, args...))
}

// object decodes raw as a JSON object and rejects keys outside allowed.
func (v *validation) object(raw json.RawMessage, where string, allowed ...string) (map[string]json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if isNull(raw) || json.Unmarshal(raw, &obj) != nil {
		v.addf("%s must be an object", where)
		return nil, false
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(allowed, k) {
			v.addf("property %s should not exist", join(where, k))
		}
	}
	return obj, true
}

func (v *validation) policy(raw json.RawMessage, create bool) policyIn {
	var in policyIn
	obj, ok := v.object(raw, "", "name", "description", "steps")
	if !ok {
		return in
	}

	if rawName, present := obj["name"]; present || create {
		var name string
		switch {
		case !present || isNull(rawName):
			v.addf("name should not be null or empty")
		case json.Unmarshal(rawName, &name) != nil:
			v.addf("name must be a string")
		default:
			name = strings.TrimSpace(name)
			switch {
			case name == "":
				v.addf("name should not be empty")
			case utf8.RuneCountInString(name) > maxName:
				v.addf("name must be shorter than or equal to %d characters", maxName)
			default:
				in.name = &name
			}
		}
	}

	if rawDesc, present := obj["description"]; present {
		in.descriptionSet = true
		if !isNull(rawDesc) {
			var desc string
			switch {
			case json.Unmarshal(rawDesc, &desc) != nil:
				v.addf("description must be a string")
			case utf8.RuneCountInString(desc) > maxDesc:
				v.addf("description must be shorter than or equal to %d characters", maxDesc)
			case desc != "": // "" is stored as null
				in.description = &desc
			}
		}
	}

	if rawSteps, present := obj["steps"]; present || create {
		in.stepsSet = true
		var items []json.RawMessage
		switch {
		case !present || isNull(rawSteps) || json.Unmarshal(rawSteps, &items) != nil:
			v.addf("steps must be an array")
		case len(items) > maxSteps:
			v.addf("steps must contain no more than %d elements", maxSteps)
		default:
			in.steps = make([]stepIn, 0, len(items))
			for i, item := range items {
				in.steps = append(in.steps, v.step(item, fmt.Sprintf("steps.%d", i)))
			}
		}
	}
	return in
}

func (v *validation) step(raw json.RawMessage, where string) stepIn {
	var st stepIn
	obj, ok := v.object(raw, where, "delayMinutes", "targets", "methods", "channelIds")
	if !ok {
		return st
	}

	var delay int
	if rawDelay, present := obj["delayMinutes"]; !present || isNull(rawDelay) || json.Unmarshal(rawDelay, &delay) != nil {
		v.addf("%s.delayMinutes must be an integer number", where)
	} else if delay < 0 || delay > maxDelay {
		v.addf("%s.delayMinutes must be between 0 and %d", where, maxDelay)
	}
	st.delay = delay

	var items []json.RawMessage
	switch rawTargets, present := obj["targets"]; {
	case !present || isNull(rawTargets) || json.Unmarshal(rawTargets, &items) != nil:
		v.addf("%s.targets must be an array", where)
	case len(items) == 0:
		v.addf("%s.targets should not be empty", where)
	case len(items) > maxTargets:
		v.addf("%s.targets must contain no more than %d elements", where, maxTargets)
	default:
		for j, item := range items {
			st.targets = append(st.targets, v.target(item, fmt.Sprintf("%s.targets.%d", where, j)))
		}
	}

	st.methods = v.stringList(obj["methods"], where+".methods", func(m string) bool {
		_, ok := methodOrder[m]
		return ok
	}, "must be one of call, sms, email, push")
	st.channelIDs = v.stringList(obj["channelIds"], where+".channelIds", acctest.IsUUID, "must be a UUID")
	return st
}

func (v *validation) target(raw json.RawMessage, where string) targetIn {
	var t targetIn
	obj, ok := v.object(raw, where, "type", "id")
	if !ok {
		return t
	}
	if rawType, present := obj["type"]; !present || json.Unmarshal(rawType, &t.typ) != nil ||
		(t.typ != "user" && t.typ != "schedule" && t.typ != "everyone") {
		v.addf("%s.type must be one of the following values: user, schedule, everyone", where)
		return t
	}

	rawID, present := obj["id"]
	hasID := present && !isNull(rawID)
	if t.typ == "everyone" {
		if hasID {
			v.addf("%s.id must be null or absent for an everyone target", where)
		}
		return t
	}
	var id string
	switch {
	case !hasID:
		v.addf("%s.id is required for a %s target", where, t.typ)
	case json.Unmarshal(rawID, &id) != nil || !acctest.IsUUID(id):
		v.addf("%s.id must be a UUID", where)
	default:
		t.id = &id
	}
	return t
}

// stringList parses an optional (absent/null → []) array of unique strings.
func (v *validation) stringList(raw json.RawMessage, where string, valid func(string) bool, rule string) []string {
	out := []string{}
	if raw == nil || isNull(raw) {
		return out
	}
	if json.Unmarshal(raw, &out) != nil {
		v.addf("%s must be an array of strings", where)
		return []string{}
	}
	seen := map[string]bool{}
	for _, s := range out {
		if !valid(s) {
			v.addf("each value in %s %s", where, rule)
		}
		if seen[s] {
			v.addf("All %s's elements must be unique", where)
		}
		seen[s] = true
	}
	return out
}

// ── service rules ──────────────────────────────────────────────────────────

// buildSteps applies the service rules (paid methods, references, labels,
// canonical ordering). existing is the stored policy on update (paid methods
// it already uses are grandfathered). A non-zero status is an error answer.
func buildSteps(f *acctest.FakeAPI, s *store, in []stepIn, existing *policy) ([]step, int, []string) {
	if s.plan != PlanPlatform {
		grandfathered := map[string]bool{}
		if existing != nil {
			for _, st := range existing.Steps {
				for _, m := range st.Methods {
					grandfathered[m] = true
				}
			}
		}
		for _, st := range in {
			for _, m := range st.methods {
				if (m == "sms" || m == "call") && !grandfathered[m] {
					return nil, http.StatusForbidden, []string{"SMS & phone call alerts is a Platform feature. Upgrade to Platform to enable it."}
				}
			}
		}
	}

	var msgs []string
	out := make([]step, 0, len(in))
	for i, st := range in {
		built := step{Position: i, DelayMinutes: st.delay, Targets: []target{}, Methods: sortedMethods(st.methods)}
		for j, t := range st.targets {
			label, msg := resolveTarget(f, t)
			if msg != "" {
				msgs = append(msgs, fmt.Sprintf("steps[%d].targets[%d].id: %s", i, j, msg))
				continue
			}
			built.Targets = append(built.Targets, target{Type: t.typ, ID: t.id, Label: label})
		}
		for k, id := range st.channelIDs {
			if _, ok := f.Lookup("notification_channel", id); !ok {
				msgs = append(msgs, fmt.Sprintf("steps[%d].channelIds[%d]: unknown notification channel %s", i, k, id))
			}
		}
		built.ChannelIDs = append([]string{}, st.channelIDs...)
		sort.Strings(built.ChannelIDs)
		out = append(out, built)
	}
	if len(msgs) > 0 {
		return nil, http.StatusBadRequest, msgs
	}
	return out, 0, nil
}

func resolveTarget(f *acctest.FakeAPI, t targetIn) (label, problem string) {
	switch t.typ {
	case "user":
		if name, ok := f.Lookup("user", *t.id); ok {
			return name, ""
		}
		return "", "unknown user " + *t.id
	case "schedule":
		if name, ok := f.Lookup("on_call_schedule", *t.id); ok {
			return name, ""
		}
		return "", "unknown on-call schedule " + *t.id
	default:
		return everyoneLbl, ""
	}
}

func sortedMethods(methods []string) []string {
	out := append([]string{}, methods...)
	sort.Slice(out, func(i, j int) bool { return methodOrder[out[i]] < methodOrder[out[j]] })
	return out
}

// ── helpers ────────────────────────────────────────────────────────────────

func isNull(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func join(where, key string) string {
	if where == "" {
		return key
	}
	return where + "." + key
}
