package oncall

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

const scheduleJSON = `{
  "id":"5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01","name":"Payments P1","color":"violet","timezone":"Europe/Paris",
  "rotationType":"weekly","byDays":["MO","TH"],"shiftMinutes":null,"rotationLengthDays":7,
  "anchorDate":"2026-01-05T08:00:00.000Z","handoffTime":"09:00",
  "participants":[{"userId":"00000000-0000-4000-9000-000000000001","name":"Ana"}],
  "icsUrl":"https://platform.mihari.io/on-call/ical/token","currentOnCall":{"userId":"00000000-0000-4000-9000-000000000001","name":"Ana"},
  "nextHandoffAt":"2026-10-05T08:00:00.000Z","createdAt":"2026-10-02T09:00:00.000Z","updatedAt":"2026-10-02T09:00:00.000Z"}`

type recorded struct {
	method, path, query string
	body                map[string]any
	rawBody             string
}

// apiServer answers every call with (status, body) and records the request.
func apiServer(t *testing.T, status int, response string) (*client.Client, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.method, rec.path, rec.query = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		rec.rawBody = string(raw)
		rec.body = nil
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.body); err != nil {
				t.Errorf("request body is not JSON: %s", raw)
			}
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Config{BaseURL: srv.URL, Token: "tok", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c, rec
}

func TestGetScheduleDecodes(t *testing.T) {
	c, rec := apiServer(t, http.StatusOK, scheduleJSON)
	s, err := GetSchedule(context.Background(), c, "5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01")
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodGet || rec.path != "/v1/on-call/schedules/5f0c1a8e-3a52-4b8f-9a55-0f1d7e1f2a01" {
		t.Fatalf("called %s %s", rec.method, rec.path)
	}
	if s.Name != "Payments P1" || s.Color != "violet" || s.Timezone != "Europe/Paris" || s.RotationType != RotationWeekly {
		t.Errorf("scalars: %+v", s)
	}
	if len(s.ByDays) != 2 || s.ShiftMinutes != nil || s.RotationLengthDays != 7 {
		t.Errorf("cadence: %+v", s)
	}
	if s.AnchorDate != "2026-01-05T08:00:00.000Z" || s.HandoffTime != "09:00" || s.ICSURL == "" {
		t.Errorf("derived: %+v", s)
	}
	if len(s.Participants) != 1 || s.Participants[0].Name != "Ana" {
		t.Errorf("participants: %+v", s.Participants)
	}
	if s.CurrentOnCall == nil || *s.CurrentOnCall.Name != "Ana" || s.NextHandoffAt == nil {
		t.Errorf("current: %+v %v", s.CurrentOnCall, s.NextHandoffAt)
	}
}

func TestListSchedulesSendsNameFilter(t *testing.T) {
	c, rec := apiServer(t, http.StatusOK, "["+scheduleJSON+"]")
	list, err := ListSchedules(context.Background(), c, "Payments P1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.path != "/v1/on-call/schedules" || rec.query != "name=Payments+P1" || len(list) != 1 {
		t.Fatalf("called %s?%s → %d items", rec.path, rec.query, len(list))
	}
	if _, err := ListSchedules(context.Background(), c, ""); err != nil || rec.query != "" {
		t.Fatalf("unfiltered list: query %q err %v", rec.query, err)
	}
}

func TestCreateScheduleBody(t *testing.T) {
	c, rec := apiServer(t, http.StatusCreated, scheduleJSON)
	_, err := CreateSchedule(context.Background(), c, ScheduleRequest{
		Name:         client.Value("Payments P1"),
		AnchorDate:   client.Value("2026-01-05T08:00:00.000Z"),
		RotationType: client.Value(RotationWeekly),
		ByDays:       client.Value([]string{"MO", "TH"}),
		ShiftMinutes: client.Null[int64](),
		Participants: client.Value([]ParticipantInput{{UserID: "u1"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPost || rec.path != "/v1/on-call/schedules" {
		t.Fatalf("called %s %s", rec.method, rec.path)
	}
	want := `{"name":"Payments P1","anchorDate":"2026-01-05T08:00:00.000Z","rotationType":"weekly",` +
		`"byDays":["MO","TH"],"shiftMinutes":null,"participants":[{"userId":"u1"}]}`
	if rec.rawBody != want {
		t.Errorf("body\n got %s\nwant %s", rec.rawBody, want)
	}
}

func TestUpdateAndDeleteSchedule(t *testing.T) {
	c, rec := apiServer(t, http.StatusOK, scheduleJSON)
	if _, err := UpdateSchedule(context.Background(), c, "abc", ScheduleRequest{Name: client.Value("x")}); err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPatch || rec.path != "/v1/on-call/schedules/abc" || rec.rawBody != `{"name":"x"}` {
		t.Fatalf("patch: %s %s %s", rec.method, rec.path, rec.rawBody)
	}

	c, rec = apiServer(t, http.StatusNoContent, "")
	if err := DeleteSchedule(context.Background(), c, "abc"); err != nil || rec.method != http.MethodDelete {
		t.Fatalf("delete: %v %s", err, rec.method)
	}
}

func TestScheduleErrors(t *testing.T) {
	c, _ := apiServer(t, http.StatusNotFound, `{"statusCode":404,"message":"On-call schedule abc not found","error":"Not Found"}`)
	if _, err := GetSchedule(context.Background(), c, "abc"); !client.IsNotFound(err) {
		t.Fatalf("want 404, got %v", err)
	}

	c, _ = apiServer(t, http.StatusConflict,
		`{"statusCode":409,"message":"On-call schedule is used by escalation policies: Payments","error":"Conflict"}`)
	err := DeleteSchedule(context.Background(), c, "abc")
	if !client.IsConflict(err) || !strings.Contains(err.Error(), "used by escalation policies: Payments") {
		t.Fatalf("want 409, got %v", err)
	}

	c, _ = apiServer(t, http.StatusBadRequest,
		`{"statusCode":400,"message":["participants: unknown or inactive users 1111"],"error":"Bad Request"}`)
	if _, err := CreateSchedule(context.Background(), c, ScheduleRequest{}); !client.IsBadRequest(err) {
		t.Fatalf("want 400, got %v", err)
	}
}
