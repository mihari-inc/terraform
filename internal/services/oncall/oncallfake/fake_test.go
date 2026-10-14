package oncallfake

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

type response struct {
	status int
	body   map[string]any
	list   []map[string]any
}

func call(t *testing.T, f *acctest.FakeAPI, method, path, body string) response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, f.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := response{status: res.StatusCode}
	if len(raw) > 0 {
		if raw[0] == '[' {
			if err := json.Unmarshal(raw, &out.list); err != nil {
				t.Fatalf("decoding %s: %v", raw, err)
			}
		} else if err := json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
	}
	return out
}

func newFake(t *testing.T) *acctest.FakeAPI {
	t.Helper()
	return acctest.NewFakeAPI(t, Register)
}

const owner = `{"userId":"` + acctest.FakeOwnerUserID + `"}`

func body(fields string) string {
	return `{"name":"Payments","anchorDate":"2026-01-05T09:00:00+01:00","participants":[` + owner + `],` + fields + `}`
}

func TestCreateNormalizesCadence(t *testing.T) {
	cases := []struct {
		name        string
		fields      string
		byDays      []any
		shift       any
		lengthDays  float64
		handoffTime string
	}{
		{"weekly sorted and deduped", `"rotationType":"weekly","byDays":["TH","MO","TH"],"timezone":"Europe/Paris"`, []any{"MO", "TH"}, nil, 7, "09:00"},
		{"daily derives 1440", `"rotationType":"daily","shiftMinutes":null`, []any{}, float64(1440), 1, "08:00"},
		{"daily accepts 1440", `"rotationType":"daily","shiftMinutes":1440,"byDays":[]`, []any{}, float64(1440), 1, "08:00"},
		{"custom rounds length", `"rotationType":"custom","shiftMinutes":2880,"timezone":"America/New_York"`, []any{}, float64(2880), 2, "03:00"},
		{"custom below a day", `"rotationType":"custom","shiftMinutes":15`, []any{}, float64(15), 1, "08:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			res := call(t, f, http.MethodPost, "/v1/on-call/schedules", body(tc.fields))
			if res.status != http.StatusCreated {
				t.Fatalf("status %d: %v", res.status, res.body)
			}
			b := res.body
			if got := b["byDays"].([]any); len(got) != len(tc.byDays) || (len(got) > 0 && got[0] != tc.byDays[0]) {
				t.Errorf("byDays = %v, want %v", got, tc.byDays)
			}
			if b["shiftMinutes"] != tc.shift {
				t.Errorf("shiftMinutes = %v, want %v", b["shiftMinutes"], tc.shift)
			}
			if b["rotationLengthDays"] != tc.lengthDays {
				t.Errorf("rotationLengthDays = %v, want %v", b["rotationLengthDays"], tc.lengthDays)
			}
			if b["handoffTime"] != tc.handoffTime {
				t.Errorf("handoffTime = %v, want %v", b["handoffTime"], tc.handoffTime)
			}
			if b["anchorDate"] != "2026-01-05T08:00:00.000Z" {
				t.Errorf("anchorDate = %v", b["anchorDate"])
			}
			if !strings.HasPrefix(b["icsUrl"].(string), PublicBaseURL+"/on-call/ical/") {
				t.Errorf("icsUrl = %v", b["icsUrl"])
			}
			if b["color"] != "aqua" {
				t.Errorf("color default = %v", b["color"])
			}
			p := b["participants"].([]any)[0].(map[string]any)
			if p["name"] != "Olivia Owner" {
				t.Errorf("participant name = %v", p["name"])
			}
			if cur, ok := b["currentOnCall"].(map[string]any); !ok || cur["userId"] != acctest.FakeOwnerUserID {
				t.Errorf("currentOnCall = %v", b["currentOnCall"])
			}
			if b["nextHandoffAt"] == nil {
				t.Error("nextHandoffAt is null")
			}
		})
	}
}

func TestCreateRejects(t *testing.T) {
	cases := map[string]string{
		"weekly without byDays":   body(`"rotationType":"weekly"`),
		"weekly with shift":       body(`"rotationType":"weekly","byDays":["MO"],"shiftMinutes":60`),
		"daily with byDays":       body(`"rotationType":"daily","byDays":["MO"]`),
		"daily with 720":          body(`"rotationType":"daily","shiftMinutes":720`),
		"custom without shift":    body(`"rotationType":"custom"`),
		"custom shift too small":  body(`"rotationType":"custom","shiftMinutes":10`),
		"bad timezone":            body(`"rotationType":"daily","timezone":"Mars/Olympus"`),
		"bad color":               body(`"rotationType":"daily","color":"pink"`),
		"bad weekday":             body(`"rotationType":"weekly","byDays":["XX"]`),
		"derived handoffTime":     body(`"rotationType":"daily","handoffTime":"09:00"`),
		"derived rotation length": body(`"rotationType":"daily","rotationLengthDays":1`),
		"missing anchor":          `{"name":"x","rotationType":"daily","participants":[` + owner + `]}`,
		"anchor without offset":   `{"name":"x","rotationType":"daily","anchorDate":"2026-01-05T09:00:00","participants":[` + owner + `]}`,
		"no participants":         `{"name":"x","rotationType":"daily","anchorDate":"2026-01-05T09:00:00Z","participants":[]}`,
		"unknown user":            `{"name":"x","rotationType":"daily","anchorDate":"2026-01-05T09:00:00Z","participants":[{"userId":"11111111-1111-4111-8111-111111111111"}]}`,
		"member id not user id":   `{"name":"x","rotationType":"daily","anchorDate":"2026-01-05T09:00:00Z","participants":[{"userId":"00000000-0000-4000-a000-000000000002"}]}`,
		"blank name":              `{"name":"  ","rotationType":"daily","anchorDate":"2026-01-05T09:00:00Z","participants":[` + owner + `]}`,
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			if res := call(t, f, http.MethodPost, "/v1/on-call/schedules", payload); res.status != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %v", res.status, res.body)
			}
		})
	}
}

func TestPatchMergesAndValidates(t *testing.T) {
	f := newFake(t)
	created := call(t, f, http.MethodPost, "/v1/on-call/schedules", body(`"rotationType":"daily"`))
	id := created.body["id"].(string)
	path := "/v1/on-call/schedules/" + id

	// Switching to weekly without clearing the stored shiftMinutes (1440) is
	// rejected: the rules apply to stored ∪ patch.
	if res := call(t, f, http.MethodPatch, path, `{"rotationType":"weekly","byDays":["MO"]}`); res.status != http.StatusBadRequest {
		t.Fatalf("merged weekly+1440: status %d", res.status)
	}
	res := call(t, f, http.MethodPatch, path, `{"rotationType":"weekly","byDays":["FR","MO"],"shiftMinutes":null}`)
	if res.status != http.StatusOK || res.body["shiftMinutes"] != nil || res.body["byDays"].([]any)[0] != "MO" {
		t.Fatalf("explicit switch: %d %v", res.status, res.body)
	}
	if res := call(t, f, http.MethodPatch, path, `{"name":null}`); res.status != http.StatusBadRequest {
		t.Fatalf("null name: status %d", res.status)
	}
	if res := call(t, f, http.MethodPatch, path, `{"name":"  Renamed "}`); res.body["name"] != "Renamed" {
		t.Fatalf("trim: %v", res.body["name"])
	}
	if res := call(t, f, http.MethodGet, "/v1/on-call/schedules?name=Renamed", ""); len(res.list) != 1 {
		t.Fatalf("name filter: %v", res.list)
	}
	if res := call(t, f, http.MethodGet, "/v1/on-call/schedules?name=Renam", ""); len(res.list) != 0 {
		t.Fatalf("name filter is exact: %v", res.list)
	}
	if name, ok := f.Lookup("on_call_schedule", id); !ok || name != "Renamed" {
		t.Fatalf("lookup = %q %v", name, ok)
	}
}

func TestNotFoundBadIDAndConflict(t *testing.T) {
	f := newFake(t)
	if res := call(t, f, http.MethodGet, "/v1/on-call/schedules/not-a-uuid", ""); res.status != http.StatusBadRequest {
		t.Fatalf("non-uuid: %d", res.status)
	}
	missing := "/v1/on-call/schedules/11111111-1111-4111-8111-111111111111"
	for _, m := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		if res := call(t, f, m, missing, `{}`); res.status != http.StatusNotFound {
			t.Fatalf("%s missing: %d", m, res.status)
		}
	}

	created := call(t, f, http.MethodPost, "/v1/on-call/schedules", body(`"rotationType":"daily"`))
	id := created.body["id"].(string)
	f.RegisterReferrer(func(kind, ref string) []string {
		if kind == "on_call_schedule" && ref == id {
			return []string{"Payments P1"}
		}
		return nil
	})
	res := call(t, f, http.MethodDelete, "/v1/on-call/schedules/"+id, "")
	if res.status != http.StatusConflict || !strings.Contains(res.body["message"].(string), "Payments P1") {
		t.Fatalf("referenced delete: %d %v", res.status, res.body)
	}
}

func TestRotationMath(t *testing.T) {
	two := []participant{{UserID: "a", Name: "A"}, {UserID: "b", Name: "B"}}
	anchor := mustTime(t, "2026-01-05T08:00:00Z") // a Monday
	shift := int64(1440)
	daily := schedule{RotationType: "daily", ShiftMinutes: &shift, Anchor: anchor, Participants: two, Timezone: "UTC"}

	cur, next := rotation(daily, mustTime(t, "2026-01-04T00:00:00Z"))
	if cur.UserID != "a" || *next != "2026-01-05T08:00:00.000Z" {
		t.Errorf("before anchor: %v %v", cur, *next)
	}
	cur, next = rotation(daily, mustTime(t, "2026-01-06T09:00:00Z"))
	if cur.UserID != "b" || *next != "2026-01-07T08:00:00.000Z" {
		t.Errorf("second shift: %v %v", cur, *next)
	}

	weekly := schedule{RotationType: "weekly", ByDays: []string{"MO", "TH"}, Anchor: anchor, Participants: two, Timezone: "UTC"}
	cur, next = rotation(weekly, mustTime(t, "2026-01-08T09:00:00Z")) // Thursday after the hand-off
	if cur.UserID != "b" || *next != "2026-01-12T08:00:00.000Z" {
		t.Errorf("weekly: %v %v", cur, *next)
	}

	if cur, next := rotation(schedule{RotationType: "daily"}, anchor); cur != nil || next != nil {
		t.Errorf("no participants: %v %v", cur, next)
	}
}

// Weekdays are UTC weekdays: Monday 00:30 in Paris is Sunday 23:30 UTC, so a
// Paris schedule listing SU hands off at the anchor and then every Sunday UTC.
func TestRotationMathWeekdaysAreUTC(t *testing.T) {
	two := []participant{{UserID: "a", Name: "A"}, {UserID: "b", Name: "B"}}
	anchor := mustTime(t, "2026-01-04T23:30:00Z") // Monday 00:30 Europe/Paris
	weekly := schedule{RotationType: "weekly", ByDays: []string{"SU"}, Anchor: anchor, Participants: two, Timezone: "Europe/Paris"}

	cur, next := rotation(weekly, mustTime(t, "2026-01-05T12:00:00Z"))
	if cur.UserID != "a" || *next != "2026-01-11T23:30:00.000Z" {
		t.Errorf("first week: %v %v", cur, *next)
	}
	cur, _ = rotation(weekly, mustTime(t, "2026-01-12T00:00:00Z"))
	if cur.UserID != "b" {
		t.Errorf("second week: %v", cur)
	}

	// MO in a Paris schedule anchored on Monday 00:30 local is the next UTC
	// Monday (Tuesday 00:30 in Paris), not the anchor itself.
	weekly.ByDays = []string{"MO"}
	cur, next = rotation(weekly, mustTime(t, "2026-01-05T12:00:00Z"))
	if cur.UserID != "a" || *next != "2026-01-05T23:30:00.000Z" {
		t.Errorf("MO: %v %v", cur, *next)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}
