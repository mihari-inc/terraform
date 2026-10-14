package oncall

import (
	"context"
	"net/url"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Rotation types accepted by the API (`rotationType`).
const (
	RotationDaily  = "daily"
	RotationWeekly = "weekly"
	RotationCustom = "custom"
)

// DailyShiftMinutes is the shift length the API stores for a daily rotation.
const DailyShiftMinutes int64 = 1440

// Bounds of a custom rotation's shift (minutes).
const (
	MinShiftMinutes int64 = 15
	MaxShiftMinutes int64 = 525600
)

// MaxParticipants bounds the rotation size.
const MaxParticipants = 50

// Colors is the schedule palette (`color`), in display order.
var Colors = []string{"aqua", "violet", "green", "amber", "coral"}

// Weekdays are the RRULE weekday codes (`byDays`), in the API's storage
// order (Monday first).
var Weekdays = []string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}

// Participant is one rotation slot of a schedule response.
type Participant struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
}

// UserRef is the person currently on call.
type UserRef struct {
	UserID *string `json:"userId"`
	Name   *string `json:"name"`
}

// Schedule is the API view of an on-call schedule (`OnCallScheduleApiView`).
type Schedule struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Color        string   `json:"color"`
	Timezone     string   `json:"timezone"`
	RotationType string   `json:"rotationType"`
	ByDays       []string `json:"byDays"`
	// ShiftMinutes is null for weekly rotations, 1440 for daily ones.
	ShiftMinutes       *int64        `json:"shiftMinutes"`
	RotationLengthDays int64         `json:"rotationLengthDays"`
	AnchorDate         string        `json:"anchorDate"`
	HandoffTime        string        `json:"handoffTime"`
	Participants       []Participant `json:"participants"`
	ICSURL             string        `json:"icsUrl"`
	CurrentOnCall      *UserRef      `json:"currentOnCall"`
	NextHandoffAt      *string       `json:"nextHandoffAt"`
	CreatedAt          string        `json:"createdAt"`
	UpdatedAt          string        `json:"updatedAt"`
}

// ParticipantInput is one rotation slot of a create/update request.
type ParticipantInput struct {
	UserID string `json:"userId"`
}

// ScheduleRequest is the body of POST and PATCH. Unset fields are omitted
// (PATCH: unchanged); ShiftMinutes may be an explicit null.
type ScheduleRequest struct {
	Name         client.Opt[string]             `json:"name,omitzero"`
	Color        client.Opt[string]             `json:"color,omitzero"`
	Timezone     client.Opt[string]             `json:"timezone,omitzero"`
	AnchorDate   client.Opt[string]             `json:"anchorDate,omitzero"`
	RotationType client.Opt[string]             `json:"rotationType,omitzero"`
	ByDays       client.Opt[[]string]           `json:"byDays,omitzero"`
	ShiftMinutes client.Opt[int64]              `json:"shiftMinutes,omitzero"`
	Participants client.Opt[[]ParticipantInput] `json:"participants,omitzero"`
}

func schedulesPath(id ...string) string {
	return client.Path(append([]string{"v1", "on-call", "schedules"}, id...)...)
}

// ListSchedules returns the organization's schedules. A non-empty name is
// passed as the `name` filter; callers still compare names exactly.
func ListSchedules(ctx context.Context, c *client.Client, name string) ([]Schedule, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out []Schedule
	if err := c.Get(ctx, schedulesPath(), q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSchedule returns one schedule (404 → client.IsNotFound).
func GetSchedule(ctx context.Context, c *client.Client, id string) (*Schedule, error) {
	var out Schedule
	if err := c.Get(ctx, schedulesPath(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSchedule creates a schedule (201).
func CreateSchedule(ctx context.Context, c *client.Client, body ScheduleRequest) (*Schedule, error) {
	var out Schedule
	if err := c.Post(ctx, schedulesPath(), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSchedule patches a schedule (200).
func UpdateSchedule(ctx context.Context, c *client.Client, id string, body ScheduleRequest) (*Schedule, error) {
	var out Schedule
	if err := c.Patch(ctx, schedulesPath(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSchedule deletes a schedule (204). The API answers 409 while an
// escalation policy step still targets it.
func DeleteSchedule(ctx context.Context, c *client.Client, id string) error {
	return c.Delete(ctx, schedulesPath(id))
}
