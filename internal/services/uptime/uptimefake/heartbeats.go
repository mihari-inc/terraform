package uptimefake

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Heartbeat is the fake's row of the `heartbeats` table.
type Heartbeat struct {
	ID                 string
	Name               string
	PingToken          string
	Cron               string
	IntervalSeconds    int64
	GraceSeconds       int64
	Status             string
	Team               *string
	Region             *string
	Tags               []string
	EscalationPolicyID *string
	NotifyOnRecover    bool
	Pauseable          bool
	NextExpectedAt     *string
	CreatedAt          string
	UpdatedAt          string
	// ScheduleSets counts the writes that carried `cron`: like the platform,
	// each one recomputes the interval and resets the next expected ping.
	ScheduleSets int
}

// HeartbeatStore holds the heartbeats in creation order.
type HeartbeatStore struct {
	byID  map[string]*Heartbeat
	order []string
}

// Get returns a heartbeat by id (nil when absent).
func (s *HeartbeatStore) Get(id string) *Heartbeat { return s.byID[id] }

// Delete removes a heartbeat (simulates a deletion in the web UI).
func (s *HeartbeatStore) Delete(id string) {
	delete(s.byID, id)
	s.order = slices.DeleteFunc(s.order, func(v string) bool { return v == id })
}

type heartbeatInput struct {
	Name               client.Opt[string]   `json:"name"`
	Cron               client.Opt[string]   `json:"cron"`
	Grace              client.Opt[int64]    `json:"grace"`
	Team               client.Opt[string]   `json:"team"`
	Region             client.Opt[string]   `json:"region"`
	Tags               client.Opt[[]string] `json:"tags"`
	EscalationPolicyID client.Opt[string]   `json:"escalationPolicyId"`
	NotifyOnRecover    client.Opt[bool]     `json:"notifyOnRecover"`
	Pauseable          client.Opt[bool]     `json:"pauseable"`
	Paused             client.Opt[bool]     `json:"paused"`
}

type heartbeatView struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Cron                 string   `json:"cron"`
	CronHuman            string   `json:"cronHuman"`
	IntervalSeconds      int64    `json:"intervalSeconds"`
	GraceSeconds         int64    `json:"graceSeconds"`
	Status               string   `json:"status"`
	LastPingAt           *string  `json:"lastPingAt"`
	LastPingRelative     string   `json:"lastPingRelative"`
	NextExpectedAt       *string  `json:"nextExpectedAt"`
	NextExpectedRelative string   `json:"nextExpectedRelative"`
	AvgDuration          *string  `json:"avgDuration"`
	TotalRuns            int64    `json:"totalRuns"`
	TotalMisses          int64    `json:"totalMisses"`
	Region               *string  `json:"region"`
	Team                 *string  `json:"team"`
	Tags                 []string `json:"tags"`
	PingURL              string   `json:"pingUrl"`
	History              []any    `json:"history"`
	Windows              []any    `json:"windows"`
	WindowStats          struct{} `json:"windowStats"`
	EscalationPolicyID   *string  `json:"escalationPolicyId"`
	Paused               bool     `json:"paused"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
}

type heartbeatDetailView struct {
	heartbeatView
	Pings            []any       `json:"pings"`
	Incidents        []any       `json:"incidents"`
	EscalationPolicy *policyView `json:"escalationPolicy"`
	NotifyOnRecover  bool        `json:"notifyOnRecover"`
	Pauseable        bool        `json:"pauseable"`
}

func registerHeartbeats(f *acctest.FakeAPI) {
	f.RegisterLookup("heartbeat", func(id string) (string, bool) {
		if h := Heartbeats(f).Get(id); h != nil {
			return h.Name, true
		}
		return "", false
	})

	f.Handle("GET /v1/uptime/heartbeats", func(w http.ResponseWriter, _ *http.Request) {
		store := Heartbeats(f)
		out := []heartbeatView{}
		// Newest first (createdAt DESC).
		for i := len(store.order) - 1; i >= 0; i-- {
			out = append(out, heartbeatSummary(f, store.byID[store.order[i]]))
		}
		acctest.WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("POST /v1/uptime/heartbeats", func(w http.ResponseWriter, r *http.Request) {
		var in heartbeatInput
		if !acctest.ReadJSON(w, r, &in) {
			return
		}
		if msgs := validateHeartbeatInput(in, true); len(msgs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, msgs...)
			return
		}
		if msg := checkHeartbeatReferences(f, in); msg != "" {
			acctest.WriteError(w, http.StatusBadRequest, msg)
			return
		}
		now := f.Now()
		h := &Heartbeat{
			ID: f.NewID(), Status: "healthy", CreatedAt: now, UpdatedAt: now,
			GraceSeconds: 120, Tags: []string{}, NotifyOnRecover: true, Pauseable: true,
		}
		h.PingToken = strings.ReplaceAll(h.ID, "-", "")[8:] // 24 hex chars, unique like the id
		applyHeartbeatInput(f, h, in)
		store := Heartbeats(f)
		store.byID[h.ID] = h
		store.order = append(store.order, h.ID)
		acctest.WriteJSON(w, http.StatusCreated, heartbeatDetail(f, h))
	})

	f.Handle("GET /v1/uptime/heartbeats/{id}", func(w http.ResponseWriter, r *http.Request) {
		h, ok := pathHeartbeat(f, w, r)
		if !ok {
			return
		}
		acctest.WriteJSON(w, http.StatusOK, heartbeatDetail(f, h))
	})

	f.Handle("PATCH /v1/uptime/heartbeats/{id}", func(w http.ResponseWriter, r *http.Request) {
		h, ok := pathHeartbeat(f, w, r)
		if !ok {
			return
		}
		var in heartbeatInput
		if !acctest.ReadJSON(w, r, &in) {
			return
		}
		if msgs := validateHeartbeatInput(in, false); len(msgs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, msgs...)
			return
		}
		if msg := checkHeartbeatReferences(f, in); msg != "" {
			acctest.WriteError(w, http.StatusBadRequest, msg)
			return
		}
		applyHeartbeatInput(f, h, in)
		h.UpdatedAt = f.Now()
		acctest.WriteJSON(w, http.StatusOK, heartbeatDetail(f, h))
	})

	f.Handle("DELETE /v1/uptime/heartbeats/{id}", func(w http.ResponseWriter, r *http.Request) {
		h, ok := pathHeartbeat(f, w, r)
		if !ok {
			return
		}
		Heartbeats(f).Delete(h.ID)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	})
}

func pathHeartbeat(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (*Heartbeat, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return nil, false
	}
	h := Heartbeats(f).Get(id)
	if h == nil {
		acctest.NotFound(w, "Heartbeat", id)
		return nil, false
	}
	return h, true
}

func validateHeartbeatInput(in heartbeatInput, create bool) []string {
	var msgs []string
	add := func(format string, args ...any) { msgs = append(msgs, fmt.Sprintf(format, args...)) }

	if (create && !in.Name.IsSet()) || in.Name.IsNull() {
		add("name should not be empty")
	} else if s, ok := in.Name.Get(); ok && isBlank(s) {
		add("name should not be empty")
	}
	if (create && !in.Cron.IsSet()) || in.Cron.IsNull() {
		add("cron should not be empty")
	} else if s, ok := in.Cron.Get(); ok && !validCron(s) {
		add("cron must be a valid 5-field cron expression")
	}
	if !create {
		nonNull := map[string]bool{
			"grace": in.Grace.IsNull(), "tags": in.Tags.IsNull(), "notifyOnRecover": in.NotifyOnRecover.IsNull(),
			"pauseable": in.Pauseable.IsNull(), "paused": in.Paused.IsNull(),
		}
		for _, field := range sortedKeys(nonNull) {
			if nonNull[field] {
				add("%s should not be null", field)
			}
		}
	}
	checkRange(&msgs, "grace", in.Grace, 0, 86400)
	if id, ok := in.EscalationPolicyID.Get(); ok && !acctest.IsUUID(id) {
		add("escalationPolicyId must be a UUID")
	}
	return msgs
}

func checkHeartbeatReferences(f *acctest.FakeAPI, in heartbeatInput) string {
	if id, ok := in.EscalationPolicyID.Get(); ok {
		if _, found := f.Lookup("escalation_policy", id); !found {
			return "escalationPolicyId: unknown escalation policy " + id
		}
	}
	return ""
}

func applyHeartbeatInput(f *acctest.FakeAPI, h *Heartbeat, in heartbeatInput) {
	setString(&h.Name, in.Name)
	if cron, ok := in.Cron.Get(); ok {
		h.Cron = cron // stored verbatim
		h.IntervalSeconds = estimateInterval(cron)
		h.ScheduleSets++
		if h.Status != "paused" {
			h.NextExpectedAt = strPtr(f.Now())
		}
	}
	setInt(&h.GraceSeconds, in.Grace)
	setNullableString(&h.Team, in.Team)
	setNullableString(&h.Region, in.Region)
	if tags, ok := in.Tags.Get(); ok {
		h.Tags = cloneStrings(tags)
	}
	if in.EscalationPolicyID.IsSet() {
		h.EscalationPolicyID = in.EscalationPolicyID.Ptr()
	}
	setBool(&h.NotifyOnRecover, in.NotifyOnRecover)
	setBool(&h.Pauseable, in.Pauseable)
	if paused, ok := in.Paused.Get(); ok {
		switch {
		case paused:
			h.Status, h.NextExpectedAt = "paused", nil
		case h.Status == "paused":
			h.Status = "healthy"
		}
	}
	if h.Status != "paused" && h.NextExpectedAt == nil {
		h.NextExpectedAt = strPtr(f.Now())
	}
}

func heartbeatSummary(f *acctest.FakeAPI, h *Heartbeat) heartbeatView {
	if h.EscalationPolicyID != nil {
		if _, ok := f.Lookup("escalation_policy", *h.EscalationPolicyID); !ok {
			h.EscalationPolicyID = nil // FK ON DELETE SET NULL
		}
	}
	return heartbeatView{
		ID: h.ID, Name: h.Name, Cron: h.Cron, CronHuman: h.Cron, IntervalSeconds: h.IntervalSeconds,
		GraceSeconds: h.GraceSeconds, Status: h.Status, LastPingRelative: "—", NextExpectedAt: h.NextExpectedAt,
		NextExpectedRelative: "—", Region: h.Region, Team: h.Team, Tags: cloneStrings(h.Tags),
		PingURL: f.URL + "/v1/uptime/heartbeats/" + h.PingToken + "/ping", History: []any{}, Windows: []any{},
		EscalationPolicyID: h.EscalationPolicyID, Paused: h.Status == "paused",
		CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt,
	}
}

func heartbeatDetail(f *acctest.FakeAPI, h *Heartbeat) heartbeatDetailView {
	view := heartbeatDetailView{
		heartbeatView: heartbeatSummary(f, h), Pings: []any{}, Incidents: []any{},
		NotifyOnRecover: h.NotifyOnRecover, Pauseable: h.Pauseable,
	}
	if h.EscalationPolicyID != nil {
		name, _ := f.Lookup("escalation_policy", *h.EscalationPolicyID)
		view.EscalationPolicy = &policyView{ID: *h.EscalationPolicyID, Name: name}
	}
	return view
}

// ── cron (a small mirror of cron-parser 4 with tz UTC) ─────────────────────

var cronMacros = map[string]int64{
	"@yearly": 365 * 86400, "@monthly": 31 * 86400, "@weekly": 7 * 86400, "@daily": 86400, "@hourly": 3600,
}

// cronBounds are the numeric ranges of second, minute, hour, day of month,
// month and day of week.
var cronBounds = [][2]int{{0, 59}, {0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}

func validCron(expr string) bool {
	if _, ok := cronMacros[expr]; ok {
		return true
	}
	fields := strings.Fields(expr)
	if len(fields) < 1 || len(fields) > 6 {
		return false
	}
	offset := len(cronBounds) - len(fields)
	for i, field := range fields {
		if !validCronField(field, cronBounds[offset+i]) {
			return false
		}
	}
	return true
}

func validCronField(field string, bounds [2]int) bool {
	for _, part := range strings.Split(field, ",") {
		base, step, hasStep := strings.Cut(part, "/")
		if hasStep {
			if n, err := strconv.Atoi(step); err != nil || n < 1 {
				return false
			}
		}
		if base == "*" || base == "?" {
			continue
		}
		lo, hi, isRange := strings.Cut(base, "-")
		for _, v := range []string{lo, hi} {
			if v == "" && !isRange {
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				// Names (JAN, MON, …) are accepted by the parser.
				if len(v) == 3 && strings.ToUpper(v) == v {
					continue
				}
				return false
			}
			if n < bounds[0] || n > bounds[1] {
				return false
			}
		}
	}
	return true
}

// estimateInterval approximates the platform's "gap between the next two
// firings" for the expressions the tests use.
func estimateInterval(expr string) int64 {
	if v, ok := cronMacros[expr]; ok {
		return v
	}
	fields := strings.Fields(expr)
	units := []int64{60, 3600, 86400}
	if len(fields) == 6 {
		units = []int64{1, 60, 3600}
	}
	for i, unit := range units {
		if i >= len(fields) {
			break
		}
		switch f := fields[i]; {
		case f == "*":
			return unit
		case strings.HasPrefix(f, "*/"):
			n, err := strconv.ParseInt(strings.TrimPrefix(f, "*/"), 10, 64)
			if err == nil && n > 0 {
				return n * unit
			}
		}
	}
	return 86400
}
