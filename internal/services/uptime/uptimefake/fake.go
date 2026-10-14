// Package uptimefake mirrors the uptime slice of the Mihari `/v1` API
// (monitors and heartbeats) for the provider's Terraform-level tests.
//
// It is written from the API contract independently of the provider's wire
// structs (it must not import internal/services/uptime), so a json tag or
// null-handling mistake in the provider shows up as a test failure.
package uptimefake

import (
	"sort"
	"strings"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// Register installs the monitor and heartbeat routes on f and registers the
// "monitor" and "heartbeat" lookups other domains validate references with.
func Register(f *acctest.FakeAPI) {
	registerMonitors(f)
	registerHeartbeats(f)
}

// Monitors returns the monitor store (call under the fake's lock, e.g. in
// f.Do) — for tests that simulate changes made in the web UI.
func Monitors(f *acctest.FakeAPI) *MonitorStore {
	return acctest.State(f, "uptime.monitors", func() *MonitorStore {
		return &MonitorStore{byID: map[string]*Monitor{}}
	})
}

// Heartbeats returns the heartbeat store (call under the fake's lock).
func Heartbeats(f *acctest.FakeAPI) *HeartbeatStore {
	return acctest.State(f, "uptime.heartbeats", func() *HeartbeatStore {
		return &HeartbeatStore{byID: map[string]*Heartbeat{}}
	})
}

// ── small helpers shared by both resources ─────────────────────────────────

func strPtr(s string) *string { return &s }

// normalizeNullable applies the platform rule "nullable strings are null,
// never empty".
func normalizeNullable(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	v := *p
	return &v
}

// uniqueSorted dedupes and sorts (regions, data source ids).
func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func cloneStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string{}, values...)
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
