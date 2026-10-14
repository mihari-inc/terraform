// Package oncallfake mirrors the `/v1/on-call/schedules` API (contract §5)
// inside acctest.FakeAPI.
//
// It is an independent reading of the contract: it does not import the oncall
// package, so a wire mistake in the provider (a json tag, a field it forgets
// to send, a key /v1 does not accept) fails the tests. Request bodies are
// parsed strictly: unknown keys — including the derived `handoffTime` and
// `rotationLengthDays` — answer 400, and the cadence rules are checked on the
// MERGED result of a PATCH (stored ∪ patch), so a provider that omits
// shiftMinutes/byDays while switching rotation type is caught.
package oncallfake

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

const (
	stateKey = "oncall"

	// PublicBaseURL is the fake's PUBLIC_BASE_URL (the platform default).
	PublicBaseURL = "http://localhost:3000"

	kindSchedule    = "on_call_schedule"
	maxName         = 120
	maxParticipants = 50
	minShift        = 15
	maxShift        = 525600
	dailyShift      = 1440
	wireTime        = "2006-01-02T15:04:05.000Z07:00"
)

var (
	colors   = []string{"aqua", "violet", "green", "amber", "coral"}
	weekdays = []string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}
	rotTypes = []string{"daily", "weekly", "custom"}

	allowedKeys = map[string]bool{
		"name": true, "color": true, "timezone": true, "anchorDate": true, "rotationType": true,
		"byDays": true, "shiftMinutes": true, "participants": true,
	}
	goWeekday = map[time.Weekday]string{
		time.Monday: "MO", time.Tuesday: "TU", time.Wednesday: "WE", time.Thursday: "TH",
		time.Friday: "FR", time.Saturday: "SA", time.Sunday: "SU",
	}
)

// ── stored objects and response shape ─────────────────────────────────────

type participant struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
}

type schedule struct {
	ID                 string
	Name               string
	Color              string
	Timezone           string
	RotationType       string
	ByDays             []string
	ShiftMinutes       *int64
	RotationLengthDays int64
	Anchor             time.Time
	Participants       []participant
	ICSToken           string
	CreatedAt          string
	UpdatedAt          string
}

type view struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Color              string        `json:"color"`
	Timezone           string        `json:"timezone"`
	RotationType       string        `json:"rotationType"`
	ByDays             []string      `json:"byDays"`
	ShiftMinutes       *int64        `json:"shiftMinutes"`
	RotationLengthDays int64         `json:"rotationLengthDays"`
	AnchorDate         string        `json:"anchorDate"`
	HandoffTime        string        `json:"handoffTime"`
	Participants       []participant `json:"participants"`
	ICSURL             string        `json:"icsUrl"`
	CurrentOnCall      *participant  `json:"currentOnCall"`
	NextHandoffAt      *string       `json:"nextHandoffAt"`
	CreatedAt          string        `json:"createdAt"`
	UpdatedAt          string        `json:"updatedAt"`
}

type store struct {
	schedules map[string]schedule
}

func getStore(f *acctest.FakeAPI) *store {
	return acctest.State(f, stateKey, func() *store {
		return &store{schedules: map[string]schedule{}}
	})
}

// Register installs the on-call routes and the "on_call_schedule" lookup.
func Register(f *acctest.FakeAPI) {
	f.RegisterLookup(kindSchedule, func(id string) (string, bool) {
		s, ok := getStore(f).schedules[id]
		return s.Name, ok
	})

	f.Handle("GET /v1/on-call/schedules", func(w http.ResponseWriter, r *http.Request) {
		name, filtered := r.URL.Query()["name"]
		now := clock(f)
		out := []view{}
		for _, s := range getStore(f).schedules {
			if filtered && s.Name != name[0] {
				continue
			}
			out = append(out, render(s, now))
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Name != out[j].Name {
				return out[i].Name < out[j].Name
			}
			return out[i].ID < out[j].ID
		})
		acctest.WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("POST /v1/on-call/schedules", func(w http.ResponseWriter, r *http.Request) {
		in, ok := readInput(w, r)
		if !ok {
			return
		}
		var errs []string
		for _, key := range []string{"name", "anchorDate", "rotationType", "participants"} {
			if !in.has(key) {
				errs = append(errs, key+" should not be empty")
			}
		}
		if len(errs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, errs...)
			return
		}
		base := schedule{Color: "aqua", Timezone: "UTC", ByDays: []string{}}
		s, errs := merge(f, base, in)
		if len(errs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, errs...)
			return
		}
		s.ID = f.NewID()
		s.ICSToken = f.NewID()
		s.CreatedAt = f.Now()
		s.UpdatedAt = s.CreatedAt
		getStore(f).schedules[s.ID] = s
		acctest.WriteJSON(w, http.StatusCreated, render(s, clock(f)))
	})

	f.Handle("GET /v1/on-call/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, ok := find(f, w, r)
		if !ok {
			return
		}
		acctest.WriteJSON(w, http.StatusOK, render(s, clock(f)))
	})

	f.Handle("PATCH /v1/on-call/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		stored, ok := find(f, w, r)
		if !ok {
			return
		}
		in, ok := readInput(w, r)
		if !ok {
			return
		}
		s, errs := merge(f, stored, in)
		if len(errs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, errs...)
			return
		}
		s.UpdatedAt = f.Now()
		getStore(f).schedules[s.ID] = s
		acctest.WriteJSON(w, http.StatusOK, render(s, clock(f)))
	})

	f.Handle("DELETE /v1/on-call/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, ok := find(f, w, r)
		if !ok {
			return
		}
		if refs := f.ReferencedBy(kindSchedule, s.ID); len(refs) > 0 {
			acctest.WriteError(w, http.StatusConflict,
				"On-call schedule is used by escalation policies: "+strings.Join(refs, ", "))
			return
		}
		delete(getStore(f).schedules, s.ID)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	})
}

func find(f *acctest.FakeAPI, w http.ResponseWriter, r *http.Request) (schedule, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return schedule{}, false
	}
	// Postgres compares uuid values case-insensitively.
	s, found := getStore(f).schedules[strings.ToLower(id)]
	if !found {
		acctest.NotFound(w, "On-call schedule", id)
		return schedule{}, false
	}
	return s, true
}

func clock(f *acctest.FakeAPI) time.Time {
	now, err := time.Parse(time.RFC3339Nano, f.Now())
	if err != nil {
		return time.Now().UTC()
	}
	return now
}

// ── request parsing ───────────────────────────────────────────────────────

type input map[string]json.RawMessage

func (in input) has(key string) bool { _, ok := in[key]; return ok }

func (in input) isNull(key string) bool { return strings.TrimSpace(string(in[key])) == "null" }

func readInput(w http.ResponseWriter, r *http.Request) (input, bool) {
	var in input
	if !acctest.ReadJSON(w, r, &in) {
		return nil, false
	}
	var errs []string
	for key := range in {
		if !allowedKeys[key] {
			errs = append(errs, "property "+key+" should not exist")
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		acctest.WriteError(w, http.StatusBadRequest, errs...)
		return nil, false
	}
	return in, true
}

// decode reads key into out; a JSON null on a NOT NULL field is a 400.
func decode(in input, key string, out any, nullable bool, errs *[]string) (present bool) {
	if !in.has(key) {
		return false
	}
	if in.isNull(key) {
		if !nullable {
			*errs = append(*errs, key+" should not be null")
		}
		return false
	}
	if err := json.Unmarshal(in[key], out); err != nil {
		*errs = append(*errs, fmt.Sprintf("%s has an invalid type: %v", key, err))
		return false
	}
	return true
}

// merge applies a create/patch body over base and returns the normalized
// result — or the validation messages (400).
func merge(f *acctest.FakeAPI, base schedule, in input) (schedule, []string) {
	s := base
	s.ByDays = append([]string{}, base.ByDays...)
	s.Participants = append([]participant{}, base.Participants...)
	var errs []string

	var name string
	if decode(in, "name", &name, false, &errs) {
		name = strings.TrimSpace(name)
		if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
			errs = append(errs, fmt.Sprintf("name must be between 1 and %d characters", maxName))
		}
		s.Name = name
	}
	var color string
	if decode(in, "color", &color, false, &errs) {
		if !contains(colors, color) {
			errs = append(errs, "color must be one of the following values: "+strings.Join(colors, ", "))
		}
		s.Color = color
	}
	var tz string
	if decode(in, "timezone", &tz, false, &errs) {
		if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" {
			errs = append(errs, "timezone must be a valid IANA time zone")
		}
		s.Timezone = tz
	}
	var anchor string
	if decode(in, "anchorDate", &anchor, false, &errs) {
		at, err := time.Parse(time.RFC3339Nano, anchor)
		if err != nil {
			errs = append(errs, "anchorDate must be a valid ISO 8601 date string with an offset")
		}
		s.Anchor = at.UTC().Truncate(time.Millisecond)
	}
	var rotation string
	if decode(in, "rotationType", &rotation, false, &errs) {
		if !contains(rotTypes, rotation) {
			errs = append(errs, "rotationType must be one of the following values: "+strings.Join(rotTypes, ", "))
		}
		s.RotationType = rotation
	}
	var days []string
	if decode(in, "byDays", &days, false, &errs) {
		for _, d := range days {
			if !contains(weekdays, d) {
				errs = append(errs, "each value in byDays must be one of the following values: "+strings.Join(weekdays, ", "))
				break
			}
		}
		s.ByDays = days
	}
	if in.has("shiftMinutes") {
		var minutes int64
		switch {
		case in.isNull("shiftMinutes"):
			s.ShiftMinutes = nil
		case decode(in, "shiftMinutes", &minutes, true, &errs):
			if minutes < minShift || minutes > maxShift {
				errs = append(errs, fmt.Sprintf("shiftMinutes must be between %d and %d", minShift, maxShift))
			}
			s.ShiftMinutes = &minutes
		}
	}
	var refs []struct {
		UserID *string `json:"userId"`
	}
	if decode(in, "participants", &refs, false, &errs) {
		participants, perrs := resolveParticipants(f, refs)
		errs = append(errs, perrs...)
		s.Participants = participants
	}
	if len(errs) > 0 {
		return base, errs
	}
	return normalize(s)
}

func resolveParticipants(f *acctest.FakeAPI, refs []struct {
	UserID *string `json:"userId"`
}) ([]participant, []string) {
	if len(refs) < 1 || len(refs) > maxParticipants {
		return nil, []string{fmt.Sprintf("participants must contain between 1 and %d elements", maxParticipants)}
	}
	var errs, unknown []string
	out := make([]participant, 0, len(refs))
	for i, ref := range refs {
		if ref.UserID == nil || !acctest.IsUUID(*ref.UserID) {
			errs = append(errs, fmt.Sprintf("participants.%d.userId must be a UUID", i))
			continue
		}
		name, ok := f.ActiveUser(*ref.UserID)
		if !ok {
			unknown = append(unknown, *ref.UserID)
			continue
		}
		out = append(out, participant{UserID: *ref.UserID, Name: name})
	}
	if len(unknown) > 0 {
		errs = append(errs, "participants: unknown or inactive users "+strings.Join(unknown, ", "))
	}
	return out, errs
}

// normalize applies the cadence rules to the merged schedule.
func normalize(s schedule) (schedule, []string) {
	var errs []string
	switch s.RotationType {
	case "weekly":
		if len(s.ByDays) == 0 {
			errs = append(errs, "byDays must contain at least one weekday for a weekly rotation")
		}
		if s.ShiftMinutes != nil {
			errs = append(errs, "shiftMinutes must be null for a weekly rotation")
		}
		s.ByDays = sortDays(s.ByDays)
		s.RotationLengthDays = 7
	case "daily":
		if len(s.ByDays) > 0 {
			errs = append(errs, "byDays must be empty for a daily rotation")
		}
		if s.ShiftMinutes != nil && *s.ShiftMinutes != dailyShift {
			errs = append(errs, fmt.Sprintf("shiftMinutes must be %d (or null) for a daily rotation", dailyShift))
		}
		daily := int64(dailyShift)
		s.ShiftMinutes = &daily
		s.ByDays = []string{}
		s.RotationLengthDays = 1
	case "custom":
		if s.ShiftMinutes == nil {
			errs = append(errs, "shiftMinutes is required for a custom rotation")
		}
		if len(s.ByDays) > 0 {
			errs = append(errs, "byDays must be empty for a custom rotation")
		}
		s.ByDays = []string{}
		if s.ShiftMinutes != nil {
			s.RotationLengthDays = int64(math.Max(1, math.Round(float64(*s.ShiftMinutes)/dailyShift)))
		}
	}
	return s, errs
}

// ── response ──────────────────────────────────────────────────────────────

func render(s schedule, now time.Time) view {
	current, next := rotation(s, now)
	return view{
		ID:                 s.ID,
		Name:               s.Name,
		Color:              s.Color,
		Timezone:           s.Timezone,
		RotationType:       s.RotationType,
		ByDays:             append([]string{}, s.ByDays...),
		ShiftMinutes:       s.ShiftMinutes,
		RotationLengthDays: s.RotationLengthDays,
		AnchorDate:         s.Anchor.UTC().Format(wireTime),
		HandoffTime:        s.Anchor.In(zone(s.Timezone)).Format("15:04"),
		Participants:       append([]participant{}, s.Participants...),
		ICSURL:             PublicBaseURL + "/on-call/ical/" + s.ICSToken,
		CurrentOnCall:      current,
		NextHandoffAt:      next,
		CreatedAt:          s.CreatedAt,
		UpdatedAt:          s.UpdatedAt,
	}
}

// rotation computes who is on call at now and the next hand-off: shift k goes
// to participants[k mod n]; before the anchor the first participant is on call.
func rotation(s schedule, now time.Time) (*participant, *string) {
	n := len(s.Participants)
	if n == 0 {
		return nil, nil
	}
	count, next := handoffs(s, now)
	index := 0
	if count > 0 {
		index = (count - 1) % n
	}
	current := s.Participants[index]
	at := next.UTC().Format(wireTime)
	return &current, &at
}

// handoffs counts the hand-offs at or before now and returns the next one.
//
// Weekly rotations hand off on each listed weekday at the anchor's time of
// day, with weekdays evaluated in UTC (the platform's rotation engine runs in
// UTC and documents it on the API): the schedule's timezone only affects the
// derived handoffTime, never which day a hand-off lands on.
func handoffs(s schedule, now time.Time) (int, time.Time) {
	if s.RotationType == "weekly" && len(s.ByDays) > 0 {
		count := 0
		for d := 0; ; d++ {
			at := s.Anchor.Add(time.Duration(d) * 24 * time.Hour)
			if !contains(s.ByDays, goWeekday[at.UTC().Weekday()]) {
				continue
			}
			if at.After(now) {
				return count, at
			}
			count++
		}
	}
	minutes := s.RotationLengthDays * dailyShift
	if s.ShiftMinutes != nil {
		minutes = *s.ShiftMinutes
	}
	shift := time.Duration(max(minutes, 1)) * time.Minute
	if now.Before(s.Anchor) {
		return 0, s.Anchor
	}
	count := int(now.Sub(s.Anchor)/shift) + 1
	return count, s.Anchor.Add(time.Duration(count) * shift)
}

func zone(tz string) *time.Location {
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		return time.UTC
	}
	return loc
}

func sortDays(days []string) []string {
	out := []string{}
	for _, d := range weekdays {
		if contains(days, d) {
			out = append(out, d)
		}
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
