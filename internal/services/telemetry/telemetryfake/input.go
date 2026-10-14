package telemetryfake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// input is a decoded, validated create/PATCH body. A nil pointer means the
// key was absent (PATCH: unchanged); clearDescription records an explicit
// `"description": null`.
type input struct {
	name             *string
	description      *string
	clearDescription bool
	environment      *string
	signals          []string
	platform         *string
	paused           *bool
}

// allowedKeys per kind. Unknown keys are rejected (stricter than the
// platform's whitelist, which silently drops them) so a provider that sends a
// key the API ignores fails loudly in tests.
var allowedKeys = map[string]map[string]bool{
	kindTelemetry: {
		"name": true, "description": true, "environment": true, "signals": true, "paused": true,
	},
	kindErrorTracking: {
		"name": true, "description": true, "environment": true, "platform": true, "paused": true,
	},
}

// decodeInput validates the body like the platform's DTOs (ValidationPipe →
// 400 with a message array). create enforces the required keys.
func decodeInput(w http.ResponseWriter, r *http.Request, kind string, create bool) (*input, bool) {
	var raw map[string]json.RawMessage
	if !acctest.ReadJSON(w, r, &raw) {
		return nil, false
	}
	p := parser{raw: raw}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowedKeys[kind][k] {
			p.fail("property %s should not exist", k)
		}
	}

	in := &input{}
	in.name = p.name(create)
	in.description, in.clearDescription = p.description()
	in.environment = p.environment()
	in.paused = p.bool("paused")
	switch kind {
	case kindTelemetry:
		in.signals = p.signals()
	case kindErrorTracking:
		in.platform = p.platform(create)
	}

	if len(p.errs) > 0 {
		acctest.WriteError(w, http.StatusBadRequest, p.errs...)
		return nil, false
	}
	return in, true
}

// apply writes the present keys onto s (PATCH semantics).
func (in *input) apply(s *Source) {
	if in.name != nil {
		s.Name = *in.name
	}
	if in.clearDescription {
		s.Description = nil
	} else if in.description != nil {
		s.Description = in.description
	}
	if in.environment != nil {
		s.Environment = *in.environment
	}
	if in.signals != nil {
		s.Signals = in.signals
	}
	if in.platform != nil {
		s.Platform = in.platform
	}
	if in.paused != nil {
		s.Paused = *in.paused
	}
}

type parser struct {
	raw  map[string]json.RawMessage
	errs []string
}

func (p *parser) fail(format string, args ...any) {
	p.errs = append(p.errs, fmt.Sprintf(format, args...))
}

func isNull(v json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(v), []byte("null")) }

// str returns (value, present, isNull) for a string key, recording a type error.
func (p *parser) str(key string) (*string, bool, bool) {
	v, ok := p.raw[key]
	if !ok {
		return nil, false, false
	}
	if isNull(v) {
		return nil, true, true
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		p.fail("%s must be a string", key)
		return nil, true, false
	}
	return &s, true, false
}

func (p *parser) name(required bool) *string {
	s, present, null := p.str("name")
	switch {
	case !present:
		if required {
			p.fail("name should not be empty")
			p.fail("name must be a string")
		}
		return nil
	case null:
		p.fail("name should not be null")
		return nil
	case s == nil:
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if n := utf8.RuneCountInString(trimmed); n < 1 || n > 255 {
		p.fail("name must be shorter than or equal to 255 characters and not empty")
		return nil
	}
	return &trimmed
}

// description: nullable; trimmed; "" is stored as null.
func (p *parser) description() (*string, bool) {
	s, present, null := p.str("description")
	if !present || (s == nil && !null) {
		return nil, false
	}
	if null {
		return nil, true
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil, true
	}
	return &trimmed, false
}

// environment: NOT NULL (absent on create = "production"); trimmed; blank → 400.
func (p *parser) environment() *string {
	s, present, null := p.str("environment")
	switch {
	case !present || (s == nil && !null):
		return nil
	case null:
		p.fail("environment should not be null")
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		p.fail("environment must not be empty")
		return nil
	}
	return &trimmed
}

func (p *parser) bool(key string) *bool {
	v, ok := p.raw[key]
	if !ok {
		return nil
	}
	if isNull(v) {
		p.fail("%s should not be null", key)
		return nil
	}
	var b bool
	if err := json.Unmarshal(v, &b); err != nil {
		p.fail("%s must be a boolean value", key)
		return nil
	}
	return &b
}

// signals: optional (create defaults to ["logs"]); when present, a non-empty
// unique subset of logs|metrics|traces (errors → 400); stored in enum order.
func (p *parser) signals() []string {
	v, ok := p.raw["signals"]
	if !ok {
		return nil
	}
	if isNull(v) {
		p.fail("signals should not be null")
		return nil
	}
	var values []string
	if err := json.Unmarshal(v, &values); err != nil {
		p.fail("signals must be an array of strings")
		return nil
	}
	if len(values) == 0 {
		p.fail("signals must contain at least 1 elements")
		return nil
	}
	seen := map[string]bool{}
	valid := true
	for _, s := range values {
		switch {
		case s == "errors":
			p.fail("signals: errors is reserved for error applications (use /v1/errors/applications)")
			valid = false
		case s != "logs" && s != "metrics" && s != "traces":
			p.fail("each value in signals must be one of the following values: logs, metrics, traces")
			valid = false
		case seen[s]:
			p.fail("All signals's elements must be unique")
			valid = false
		}
		seen[s] = true
	}
	if !valid {
		return nil
	}
	return inEnumOrder(values)
}

func (p *parser) platform(required bool) *string {
	s, present, null := p.str("platform")
	switch {
	case !present:
		if required {
			p.fail("platform must be one of the following values: %s", strings.Join(Platforms, ", "))
		}
		return nil
	case null:
		p.fail("platform should not be null")
		return nil
	case s == nil:
		return nil
	}
	for _, candidate := range Platforms {
		if *s == candidate {
			return s
		}
	}
	p.fail("platform must be one of the following values: %s", strings.Join(Platforms, ", "))
	return nil
}
