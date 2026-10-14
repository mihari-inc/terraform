// Package notificationfake mirrors `/v1/notification-channels` (contract §6)
// for the provider's fake-mode tests.
//
// It is an independent reading of the contract: it does not import the
// provider's notification package, so a wrong json tag or a missing field on
// the provider side fails the tests instead of being mirrored here.
package notificationfake

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// LookupKind is the reference kind this package registers.
const LookupKind = "notification_channel"

const (
	stateKey = "notification_channels"
	label    = "Notification channel"
	basePath = "/v1/notification-channels"
)

// Channel is the stored channel and the response view model.
type Channel struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Enabled   bool              `json:"enabled"`
	Config    map[string]string `json:"config"`
	CreatedAt string            `json:"createdAt"`
	UpdatedAt string            `json:"updatedAt"`
}

type store struct {
	channels map[string]Channel
}

func newStore() *store { return &store{channels: map[string]Channel{}} }

// sorted returns the channels ordered like the platform: name ASC (ties by
// creation, then id).
func (s *store) sorted() []Channel {
	out := slices.Collect(maps.Values(s.channels))
	slices.SortFunc(out, func(a, b Channel) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		if c := strings.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Register installs the notification channel routes and the
// "notification_channel" lookup.
func Register(f *acctest.FakeAPI) {
	var st *store
	f.Do(func() { st = acctest.State(f, stateKey, newStore) })

	f.RegisterLookup(LookupKind, func(id string) (string, bool) {
		ch, ok := st.channels[id]
		return ch.Name, ok
	})

	f.Handle("GET "+basePath, func(w http.ResponseWriter, r *http.Request) {
		name, filtered := r.URL.Query()["name"]
		out := []Channel{}
		for _, ch := range st.sorted() {
			if !filtered || ch.Name == name[0] {
				out = append(out, ch)
			}
		}
		acctest.WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("POST "+basePath, func(w http.ResponseWriter, r *http.Request) {
		var body fields
		if !acctest.ReadJSON(w, r, &body) {
			return
		}
		ch, problems := createChannel(body)
		if len(problems) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, problems...)
			return
		}
		ch.ID = f.NewID()
		ch.CreatedAt = f.Now()
		ch.UpdatedAt = ch.CreatedAt
		st.channels[ch.ID] = ch
		acctest.WriteJSON(w, http.StatusCreated, ch)
	})

	f.Handle("GET "+basePath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		ch, ok := find(w, r, st)
		if ok {
			acctest.WriteJSON(w, http.StatusOK, ch)
		}
	})

	f.Handle("PATCH "+basePath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		ch, ok := find(w, r, st)
		if !ok {
			return
		}
		var body fields
		if !acctest.ReadJSON(w, r, &body) {
			return
		}
		updated, problems := patchChannel(ch, body)
		if len(problems) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, problems...)
			return
		}
		updated.UpdatedAt = f.Now()
		st.channels[updated.ID] = updated
		acctest.WriteJSON(w, http.StatusOK, updated)
	})

	f.Handle("DELETE "+basePath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		ch, ok := find(w, r, st)
		if !ok {
			return
		}
		// Escalation steps linking the channel lose the link (ON DELETE CASCADE):
		// their domain resolves channels through the lookup, which now misses.
		delete(st.channels, ch.ID)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	})
}

func find(w http.ResponseWriter, r *http.Request, st *store) (Channel, bool) {
	id, ok := acctest.PathID(w, r, "id")
	if !ok {
		return Channel{}, false
	}
	ch, ok := st.channels[id]
	if !ok {
		acctest.NotFound(w, label, id)
		return Channel{}, false
	}
	return ch, true
}

// createChannel validates a POST body (every problem reported at once, like
// the ValidationPipe) and returns the channel to store.
func createChannel(body fields) (Channel, []string) {
	problems := body.unknownKeys("name", "type", "enabled", "config")

	name, msg := validName(body)
	problems = appendIf(problems, msg)

	channelType, ok := body.string("type")
	if !ok || !contains(channelTypes, channelType) {
		problems = append(problems, "type must be one of the following values: "+strings.Join(channelTypes, ", "))
	}

	enabled := true
	if body.has("enabled") {
		b, ok := body.bool("enabled")
		if !ok {
			problems = append(problems, "enabled must be a boolean value")
		}
		enabled = b
	}

	var cfg map[string]string
	switch {
	case !body.has("config") || body.isNull("config"):
		problems = append(problems, "config must be an object")
	case contains(channelTypes, channelType):
		var cfgProblems []string
		cfg, cfgProblems = validConfig(channelType, body["config"])
		problems = append(problems, cfgProblems...)
	}

	return Channel{Name: name, Type: channelType, Enabled: enabled, Config: cfg}, problems
}

// patchChannel applies PATCH semantics to a copy of ch: absent = unchanged,
// null on these NOT NULL fields = 400, `config` replaced wholesale, `type`
// immutable.
func patchChannel(ch Channel, body fields) (Channel, []string) {
	out := ch
	out.Config = maps.Clone(ch.Config)
	problems := body.unknownKeys("name", "type", "enabled", "config")

	if body.has("name") {
		name, msg := validName(body)
		problems = appendIf(problems, msg)
		out.Name = name
	}

	if body.has("type") {
		t, ok := body.string("type")
		switch {
		case !ok || body.isNull("type"):
			problems = append(problems, "type must be one of the following values: "+strings.Join(channelTypes, ", "))
		case t != ch.Type:
			problems = append(problems, "type cannot be changed")
		}
	}

	if body.has("enabled") {
		b, ok := body.bool("enabled")
		if !ok {
			problems = append(problems, "enabled must be a boolean value")
		}
		out.Enabled = b
	}

	if body.has("config") {
		if body.isNull("config") {
			problems = append(problems, "config should not be null")
		} else {
			cfg, cfgProblems := validConfig(ch.Type, body["config"])
			problems = append(problems, cfgProblems...)
			out.Config = cfg
		}
	}
	return out, problems
}

func appendIf(problems []string, msg string) []string {
	if msg == "" {
		return problems
	}
	return append(problems, msg)
}

// MarshalJSON keeps `config` an object even when empty.
func (c Channel) MarshalJSON() ([]byte, error) {
	type wire Channel
	w := wire(c)
	if w.Config == nil {
		w.Config = map[string]string{}
	}
	b, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("encoding notification channel %s: %w", c.ID, err)
	}
	return b, nil
}
