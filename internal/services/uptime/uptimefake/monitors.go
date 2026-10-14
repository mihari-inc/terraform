package uptimefake

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// Monitor is the fake's row of the `monitors` table (plus its links).
type Monitor struct {
	ID                        string
	Name                      string
	Type                      string
	Target                    string
	Method                    *string
	ExpectedStatusCode        *int64
	Keyword                   *string
	RequestBody               *string
	RequestHeaders            []Header
	FollowRedirects           bool
	DNSRecordType             *string
	DNSExpectedValue          *string
	IntervalSeconds           int64
	TimeoutMs                 int64
	Retries                   int64
	DegradedThresholdMs       int64
	VerifySSL                 bool
	SSLExpiryThresholdDays    *int64
	DomainExpiryThresholdDays *int64
	ExpiryAlertVia            *string
	SeverityOnDown            *string
	Regions                   []string
	Team                      *string
	Tags                      []string
	EscalationPolicyID        *string
	GithubRepo                *string
	DataSourceIDs             []string
	Status                    string
	CreatedAt                 string
	UpdatedAt                 string
}

// Header is one stored request header.
type Header struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// MonitorStore holds the monitors in creation order.
type MonitorStore struct {
	byID  map[string]*Monitor
	order []string
}

// Get returns a monitor by id (nil when absent).
func (s *MonitorStore) Get(id string) *Monitor { return s.byID[id] }

// Delete removes a monitor (simulates a deletion in the web UI).
func (s *MonitorStore) Delete(id string) {
	delete(s.byID, id)
	s.order = slices.DeleteFunc(s.order, func(v string) bool { return v == id })
}

func (s *MonitorStore) all() []*Monitor {
	out := make([]*Monitor, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.byID[id])
	}
	return out
}

// ── wire shapes (independent of the provider's api.go) ─────────────────────

type headerInput struct {
	Key   *string `json:"key"`
	Value *string `json:"value"`
}

type monitorInput struct {
	Name                      client.Opt[string]        `json:"name"`
	Type                      client.Opt[string]        `json:"type"`
	Target                    client.Opt[string]        `json:"target"`
	Method                    client.Opt[string]        `json:"method"`
	ExpectedStatusCode        client.Opt[int64]         `json:"expectedStatusCode"`
	Keyword                   client.Opt[string]        `json:"keyword"`
	RequestBody               client.Opt[string]        `json:"requestBody"`
	RequestHeaders            client.Opt[[]headerInput] `json:"requestHeaders"`
	FollowRedirects           client.Opt[bool]          `json:"followRedirects"`
	DNSRecordType             client.Opt[string]        `json:"dnsRecordType"`
	DNSExpectedValue          client.Opt[string]        `json:"dnsExpectedValue"`
	IntervalSeconds           client.Opt[int64]         `json:"intervalSeconds"`
	TimeoutMs                 client.Opt[int64]         `json:"timeoutMs"`
	Retries                   client.Opt[int64]         `json:"retries"`
	DegradedThresholdMs       client.Opt[int64]         `json:"degradedThresholdMs"`
	VerifySSL                 client.Opt[bool]          `json:"verifySsl"`
	SSLExpiryThresholdDays    client.Opt[int64]         `json:"sslExpiryThresholdDays"`
	DomainExpiryThresholdDays client.Opt[int64]         `json:"domainExpiryThresholdDays"`
	ExpiryAlertVia            client.Opt[string]        `json:"expiryAlertVia"`
	SeverityOnDown            client.Opt[string]        `json:"severityOnDown"`
	Regions                   client.Opt[[]string]      `json:"regions"`
	Team                      client.Opt[string]        `json:"team"`
	Tags                      client.Opt[[]string]      `json:"tags"`
	EscalationPolicyID        client.Opt[string]        `json:"escalationPolicyId"`
	RepoPath                  client.Opt[string]        `json:"repoPath"`
	GithubRepo                client.Opt[string]        `json:"githubRepo"`
	DataSourceIDs             client.Opt[[]string]      `json:"dataSourceIds"`
	Paused                    client.Opt[bool]          `json:"paused"`
}

type policyView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type uptimeView struct {
	H24 *float64 `json:"h24"`
	D7  *float64 `json:"d7"`
	D30 *float64 `json:"d30"`
	D90 *float64 `json:"d90"`
}

type monitorSummaryView struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Type                string     `json:"type"`
	Method              *string    `json:"method"`
	StatusCode          *int64     `json:"statusCode"`
	Target              string     `json:"target"`
	Status              string     `json:"status"`
	ResponseTimeMs      *int64     `json:"responseTimeMs"`
	P95                 *int64     `json:"p95"`
	P99                 *int64     `json:"p99"`
	Uptime              uptimeView `json:"uptime"`
	IntervalSeconds     int64      `json:"intervalSeconds"`
	Regions             []string   `json:"regions"`
	Team                *string    `json:"team"`
	Tags                []string   `json:"tags"`
	LastCheckedAt       *string    `json:"lastCheckedAt"`
	LastCheckedRelative string     `json:"lastCheckedRelative"`
	History             []any      `json:"history"`
	Days                []any      `json:"days"`
	SSLExpiresAt        *string    `json:"sslExpiresAt"`
	EscalationPolicyID  *string    `json:"escalationPolicyId"`
	Paused              bool       `json:"paused"`
	CreatedAt           string     `json:"createdAt"`
	UpdatedAt           string     `json:"updatedAt"`
}

type monitorConfigView struct {
	TimeoutMs                 int64       `json:"timeoutMs"`
	Retries                   int64       `json:"retries"`
	DegradedThresholdMs       int64       `json:"degradedThresholdMs"`
	FollowRedirects           bool        `json:"followRedirects"`
	RequestHeaders            []Header    `json:"requestHeaders"`
	RequestBody               *string     `json:"requestBody"`
	Keyword                   *string     `json:"keyword"`
	ExpectedStatusCode        *int64      `json:"expectedStatusCode"`
	DNSRecordType             *string     `json:"dnsRecordType"`
	DNSExpectedValue          *string     `json:"dnsExpectedValue"`
	EscalationPolicy          *policyView `json:"escalationPolicy"`
	SeverityOnDown            *string     `json:"severityOnDown"`
	VerifySSL                 bool        `json:"verifySsl"`
	SSLExpiryThresholdDays    *int64      `json:"sslExpiryThresholdDays"`
	DomainExpiryThresholdDays *int64      `json:"domainExpiryThresholdDays"`
	DomainExpiresAt           *string     `json:"domainExpiresAt"`
	GithubRepo                *string     `json:"githubRepo"`
	DataSourceIDs             []string    `json:"dataSourceIds"`
	ExpiryAlertVia            *string     `json:"expiryAlertVia"`
}

type monitorDetailView struct {
	monitorSummaryView
	ResponseSeries   []int             `json:"responseSeries"`
	ResponseTimeline []any             `json:"responseTimeline"`
	Events           []any             `json:"events"`
	Incidents        []any             `json:"incidents"`
	Config           monitorConfigView `json:"config"`
}

// ── routes ─────────────────────────────────────────────────────────────────

func registerMonitors(f *acctest.FakeAPI) {
	f.RegisterLookup("monitor", func(id string) (string, bool) {
		if m := Monitors(f).Get(id); m != nil {
			return m.Name, true
		}
		return "", false
	})

	f.Handle("GET /v1/uptime/monitors", func(w http.ResponseWriter, _ *http.Request) {
		out := []monitorSummaryView{}
		for _, m := range Monitors(f).all() {
			out = append(out, monitorSummary(f, m))
		}
		acctest.WriteJSON(w, http.StatusOK, out)
	})

	f.Handle("POST /v1/uptime/monitors", func(w http.ResponseWriter, r *http.Request) {
		var in monitorInput
		if !acctest.ReadJSON(w, r, &in) {
			return
		}
		if msgs := validateMonitorInput(in, true); len(msgs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, msgs...)
			return
		}
		if msg := checkMonitorReferences(f, in, nil); msg != "" {
			acctest.WriteError(w, http.StatusBadRequest, msg)
			return
		}
		now := f.Now()
		m := &Monitor{
			ID: f.NewID(), Status: "up", CreatedAt: now, UpdatedAt: now,
			// Server defaults (MonitorsService.create).
			ExpectedStatusCode: ptrInt(200), RequestHeaders: []Header{}, FollowRedirects: true,
			IntervalSeconds: 60, TimeoutMs: 10000, Retries: 2, DegradedThresholdMs: 1000, VerifySSL: true,
			Regions: []string{"EU-WEST-1"}, Tags: []string{}, DataSourceIDs: []string{},
		}
		applyMonitorInput(m, in, true)
		store := Monitors(f)
		store.byID[m.ID] = m
		store.order = append(store.order, m.ID)
		acctest.WriteJSON(w, http.StatusCreated, monitorDetail(f, m))
	})

	f.Handle("GET /v1/uptime/monitors/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := acctest.PathID(w, r, "id")
		if !ok {
			return
		}
		m := Monitors(f).Get(id)
		if m == nil {
			acctest.NotFound(w, "Monitor", id)
			return
		}
		acctest.WriteJSON(w, http.StatusOK, monitorDetail(f, m))
	})

	f.Handle("PATCH /v1/uptime/monitors/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := acctest.PathID(w, r, "id")
		if !ok {
			return
		}
		m := Monitors(f).Get(id)
		if m == nil {
			acctest.NotFound(w, "Monitor", id)
			return
		}
		var in monitorInput
		if !acctest.ReadJSON(w, r, &in) {
			return
		}
		if msgs := validateMonitorInput(in, false); len(msgs) > 0 {
			acctest.WriteError(w, http.StatusBadRequest, msgs...)
			return
		}
		if msg := checkMonitorReferences(f, in, m); msg != "" {
			acctest.WriteError(w, http.StatusBadRequest, msg)
			return
		}
		applyMonitorInput(m, in, false)
		m.UpdatedAt = f.Now()
		acctest.WriteJSON(w, http.StatusOK, monitorDetail(f, m))
	})

	f.Handle("DELETE /v1/uptime/monitors/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := acctest.PathID(w, r, "id")
		if !ok {
			return
		}
		store := Monitors(f)
		if store.Get(id) == nil {
			acctest.NotFound(w, "Monitor", id)
			return
		}
		store.Delete(id)
		acctest.WriteJSON(w, http.StatusNoContent, nil)
	})
}

// ── validation (ValidationPipe DTO rules, then service rules) ──────────────

var (
	monitorTypes    = []string{"http", "tcp", "ping", "ssl", "dns", "browser"}
	httpMethods     = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}
	githubRepoRegex = regexp.MustCompile(`^$|^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
)

func validateMonitorInput(in monitorInput, create bool) []string {
	var msgs []string
	add := func(format string, args ...any) { msgs = append(msgs, fmt.Sprintf(format, args...)) }

	// Required on create; @OptionalNonNull (+ @IsNotEmpty) on update.
	requiredString := func(field string, v client.Opt[string]) {
		switch {
		case create && !v.IsSet(), v.IsNull():
			add("%s should not be empty", field)
		case v.IsSet():
			if s, _ := v.Get(); isBlank(s) {
				add("%s should not be empty", field)
			}
		}
	}
	requiredString("name", in.Name)
	requiredString("target", in.Target)
	if (create && !in.Type.IsSet()) || in.Type.IsNull() {
		add("type must be one of the following values: %v", monitorTypes)
	} else if t, ok := in.Type.Get(); ok && !slices.Contains(monitorTypes, t) {
		add("type must be one of the following values: %v", monitorTypes)
	}

	if !create {
		nonNull := map[string]bool{
			"timeoutMs": in.TimeoutMs.IsNull(), "retries": in.Retries.IsNull(),
			"degradedThresholdMs": in.DegradedThresholdMs.IsNull(), "followRedirects": in.FollowRedirects.IsNull(),
			"verifySsl": in.VerifySSL.IsNull(), "requestHeaders": in.RequestHeaders.IsNull(),
			"tags": in.Tags.IsNull(), "intervalSeconds": in.IntervalSeconds.IsNull(), "paused": in.Paused.IsNull(),
		}
		for _, field := range sortedKeys(nonNull) {
			if nonNull[field] {
				add("%s should not be null", field)
			}
		}
	}

	if v, ok := in.Method.Get(); ok && !slices.Contains(httpMethods, v) {
		add("method must be one of the following values: %v", httpMethods)
	}
	minInterval := int64(30)
	if !create {
		minInterval = 10 // UpdateMonitorDto: the service enforces 30 on a change
	}
	checkRange(&msgs, "expectedStatusCode", in.ExpectedStatusCode, 100, 599)
	checkRange(&msgs, "intervalSeconds", in.IntervalSeconds, minInterval, 86400)
	checkRange(&msgs, "timeoutMs", in.TimeoutMs, 1000, 60000)
	checkRange(&msgs, "retries", in.Retries, 0, 10)
	checkRange(&msgs, "degradedThresholdMs", in.DegradedThresholdMs, 100, 1<<53)
	checkRange(&msgs, "sslExpiryThresholdDays", in.SSLExpiryThresholdDays, 1, 365)
	checkRange(&msgs, "domainExpiryThresholdDays", in.DomainExpiryThresholdDays, 1, 365)

	if headers, ok := in.RequestHeaders.Get(); ok {
		for i, h := range headers {
			if h.Key == nil || h.Value == nil {
				add("requestHeaders.%d.key and value must be strings", i)
			}
		}
	}
	if id, ok := in.EscalationPolicyID.Get(); ok && !acctest.IsUUID(id) {
		add("escalationPolicyId must be a UUID")
	}
	if ids, ok := in.DataSourceIDs.Get(); ok {
		for _, id := range ids {
			if !acctest.IsUUID(id) {
				add("each value in dataSourceIds must be a UUID")
				break
			}
		}
	}
	if repo, ok := in.GithubRepo.Get(); ok && !githubRepoRegex.MatchString(repo) {
		add("githubRepo must match owner/repo")
	}
	return msgs
}

func checkRange(msgs *[]string, field string, v client.Opt[int64], lo, hi int64) {
	n, ok := v.Get()
	if !ok {
		return
	}
	if n < lo {
		*msgs = append(*msgs, fmt.Sprintf("%s must not be less than %d", field, lo))
	}
	if n > hi {
		*msgs = append(*msgs, fmt.Sprintf("%s must not be greater than %d", field, hi))
	}
}

// checkMonitorReferences applies the /v1 service rules: privileged and
// reference fields are validated, never silently dropped.
func checkMonitorReferences(f *acctest.FakeAPI, in monitorInput, existing *Monitor) string {
	if in.RepoPath.IsSet() {
		return "repoPath cannot be set through the API"
	}
	if n, ok := in.IntervalSeconds.Get(); ok && n < 30 && (existing == nil || existing.IntervalSeconds != n) {
		return "intervalSeconds must be at least 30 seconds"
	}
	if regions, ok := in.Regions.Get(); ok {
		for _, code := range regions {
			if !f.RegionEnabled(code) {
				return "regions: unknown or disabled region " + code
			}
		}
	}
	if id, ok := in.EscalationPolicyID.Get(); ok {
		if _, found := f.Lookup("escalation_policy", id); !found {
			return "escalationPolicyId: unknown escalation policy " + id
		}
	}
	if ids, ok := in.DataSourceIDs.Get(); ok {
		for _, id := range ids {
			if _, found := f.Lookup("data_source", id); !found {
				return "dataSourceIds: unknown data source " + id
			}
		}
	}
	return ""
}

// applyMonitorInput merges a validated body (PATCH semantics: absent =
// unchanged, null = cleared), then applies pause/resume last.
func applyMonitorInput(m *Monitor, in monitorInput, create bool) {
	setString(&m.Name, in.Name)
	setString(&m.Type, in.Type)
	setString(&m.Target, in.Target)
	setNullableString(&m.Method, in.Method)
	if in.ExpectedStatusCode.IsSet() {
		m.ExpectedStatusCode = in.ExpectedStatusCode.Ptr()
		if create && m.ExpectedStatusCode == nil {
			m.ExpectedStatusCode = ptrInt(200) // `dto.expectedStatusCode ?? 200`
		}
	}
	setNullableString(&m.Keyword, in.Keyword)
	setNullableString(&m.RequestBody, in.RequestBody)
	if headers, ok := in.RequestHeaders.Get(); ok {
		m.RequestHeaders = []Header{}
		for _, h := range headers {
			m.RequestHeaders = append(m.RequestHeaders, Header{Key: *h.Key, Value: *h.Value})
		}
	}
	setBool(&m.FollowRedirects, in.FollowRedirects)
	setNullableString(&m.DNSRecordType, in.DNSRecordType)
	setNullableString(&m.DNSExpectedValue, in.DNSExpectedValue)
	setInt(&m.IntervalSeconds, in.IntervalSeconds)
	setInt(&m.TimeoutMs, in.TimeoutMs)
	setInt(&m.Retries, in.Retries)
	setInt(&m.DegradedThresholdMs, in.DegradedThresholdMs)
	setBool(&m.VerifySSL, in.VerifySSL)
	if in.SSLExpiryThresholdDays.IsSet() {
		m.SSLExpiryThresholdDays = in.SSLExpiryThresholdDays.Ptr()
	}
	if in.DomainExpiryThresholdDays.IsSet() {
		m.DomainExpiryThresholdDays = in.DomainExpiryThresholdDays.Ptr()
	}
	setNullableString(&m.ExpiryAlertVia, in.ExpiryAlertVia)
	setNullableString(&m.SeverityOnDown, in.SeverityOnDown)
	if in.Regions.IsSet() {
		regions, _ := in.Regions.Get()
		m.Regions = uniqueSorted(regions)
		if len(m.Regions) == 0 {
			m.Regions = []string{"EU-WEST-1"} // RegionsService fallback
		}
	}
	setNullableString(&m.Team, in.Team)
	if tags, ok := in.Tags.Get(); ok {
		m.Tags = cloneStrings(tags)
	}
	if in.EscalationPolicyID.IsSet() {
		m.EscalationPolicyID = in.EscalationPolicyID.Ptr()
	}
	setNullableString(&m.GithubRepo, in.GithubRepo)
	if in.DataSourceIDs.IsSet() {
		ids, _ := in.DataSourceIDs.Get()
		m.DataSourceIDs = uniqueSorted(ids)
	}
	if paused, ok := in.Paused.Get(); ok {
		switch {
		case paused:
			m.Status = "paused"
		case m.Status == "paused":
			m.Status = "up"
		}
	}
}

func setString(dst *string, v client.Opt[string]) {
	if s, ok := v.Get(); ok {
		*dst = s
	}
}

func setNullableString(dst **string, v client.Opt[string]) {
	if v.IsSet() {
		*dst = normalizeNullable(v.Ptr())
	}
}

func setInt(dst *int64, v client.Opt[int64]) {
	if n, ok := v.Get(); ok {
		*dst = n
	}
}

func setBool(dst *bool, v client.Opt[bool]) {
	if b, ok := v.Get(); ok {
		*dst = b
	}
}

func ptrInt(n int64) *int64 { return &n }

// ── serialization ──────────────────────────────────────────────────────────

// resolveLinks emulates the foreign keys: a deleted escalation policy sets
// escalationPolicyId to NULL, a deleted data source drops its link row.
func resolveLinks(f *acctest.FakeAPI, m *Monitor) *policyView {
	var policy *policyView
	if m.EscalationPolicyID != nil {
		if name, ok := f.Lookup("escalation_policy", *m.EscalationPolicyID); ok {
			policy = &policyView{ID: *m.EscalationPolicyID, Name: name}
		} else {
			m.EscalationPolicyID = nil
		}
	}
	m.DataSourceIDs = slices.DeleteFunc(m.DataSourceIDs, func(id string) bool {
		_, ok := f.Lookup("data_source", id)
		return !ok
	})
	return policy
}

func monitorSummary(f *acctest.FakeAPI, m *Monitor) monitorSummaryView {
	resolveLinks(f, m)
	return monitorSummaryView{
		ID: m.ID, Name: m.Name, Type: m.Type, Method: m.Method, StatusCode: m.ExpectedStatusCode,
		Target: m.Target, Status: m.Status, IntervalSeconds: m.IntervalSeconds,
		Regions: uniqueSorted(m.Regions), Team: m.Team, Tags: cloneStrings(m.Tags),
		LastCheckedRelative: "—", History: []any{}, Days: []any{},
		EscalationPolicyID: m.EscalationPolicyID, Paused: m.Status == "paused",
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func monitorDetail(f *acctest.FakeAPI, m *Monitor) monitorDetailView {
	policy := resolveLinks(f, m)
	return monitorDetailView{
		monitorSummaryView: monitorSummary(f, m),
		ResponseSeries:     []int{}, ResponseTimeline: []any{}, Events: []any{}, Incidents: []any{},
		Config: monitorConfigView{
			TimeoutMs: m.TimeoutMs, Retries: m.Retries, DegradedThresholdMs: m.DegradedThresholdMs,
			FollowRedirects: m.FollowRedirects, RequestHeaders: append([]Header{}, m.RequestHeaders...),
			RequestBody: m.RequestBody, Keyword: m.Keyword, ExpectedStatusCode: m.ExpectedStatusCode,
			DNSRecordType: m.DNSRecordType, DNSExpectedValue: m.DNSExpectedValue, EscalationPolicy: policy,
			SeverityOnDown: m.SeverityOnDown, VerifySSL: m.VerifySSL, SSLExpiryThresholdDays: m.SSLExpiryThresholdDays,
			DomainExpiryThresholdDays: m.DomainExpiryThresholdDays, GithubRepo: m.GithubRepo,
			DataSourceIDs: uniqueSorted(m.DataSourceIDs), ExpiryAlertVia: m.ExpiryAlertVia,
		},
	}
}
