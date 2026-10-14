package notificationfake

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Contract §6 rules, read independently from the provider package.

const maxNameLength = 255

var channelTypes = []string{"email", "webhook", "slack"}

// configKeyByType is the ONLY config key each type accepts.
var configKeyByType = map[string]string{
	"email":   "to",
	"webhook": "url",
	"slack":   "webhookUrl",
}

// fields is a JSON object decoded with key presence preserved, so PATCH can
// tell "absent" (unchanged) from "null" (clear / 400 on NOT NULL fields).
type fields map[string]json.RawMessage

func (fs fields) has(key string) bool { _, ok := fs[key]; return ok }

func (fs fields) isNull(key string) bool {
	raw, ok := fs[key]
	return ok && strings.TrimSpace(string(raw)) == "null"
}

// unknownKeys lists keys outside allowed, sorted (the platform's DTO
// whitelist; the fake refuses them so a misspelled json tag fails loudly).
func (fs fields) unknownKeys(allowed ...string) []string {
	var out []string
	for k := range fs {
		if !contains(allowed, k) {
			out = append(out, fmt.Sprintf("property %s should not exist", k))
		}
	}
	sort.Strings(out)
	return out
}

func (fs fields) string(key string) (string, bool) {
	var s string
	if err := json.Unmarshal(fs[key], &s); err != nil {
		return "", false
	}
	return s, true
}

func (fs fields) bool(key string) (bool, bool) {
	var b bool
	if err := json.Unmarshal(fs[key], &b); err != nil || fs.isNull(key) {
		return false, false
	}
	return b, true
}

// validName trims and checks a channel name.
func validName(fs fields) (string, string) {
	if fs.isNull("name") {
		return "", "name should not be null"
	}
	s, ok := fs.string("name")
	if !ok {
		return "", "name must be a string"
	}
	s = strings.TrimSpace(s)
	// class-validator's @Length counts characters, not bytes.
	if n := utf8.RuneCountInString(s); n < 1 || n > maxNameLength {
		return "", fmt.Sprintf("name must be between 1 and %d characters", maxNameLength)
	}
	return s, ""
}

// validConfig checks that raw holds exactly the key of channelType with a
// valid value, and returns the config to store.
func validConfig(channelType string, raw json.RawMessage) (map[string]string, []string) {
	want := configKeyByType[channelType]
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg == nil {
		return nil, []string{"config must be an object"}
	}

	var problems []string
	for k := range cfg {
		if k != want {
			problems = append(problems, fmt.Sprintf("config.%s is not allowed for a %s channel (expected only config.%s)", k, channelType, want))
		}
	}
	sort.Strings(problems)

	value, present := cfg[want]
	if !present {
		return nil, append(problems, fmt.Sprintf("config.%s is required for a %s channel", want, channelType))
	}
	var s string
	if err := json.Unmarshal(value, &s); err != nil || strings.TrimSpace(string(value)) == "null" {
		return nil, append(problems, fmt.Sprintf("config.%s must be a string", want))
	}
	if msg := validDestination(channelType, s); msg != "" {
		problems = append(problems, msg)
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return map[string]string{want: s}, nil
}

var emailRe = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

func validDestination(channelType, value string) string {
	switch channelType {
	case "email":
		if !emailRe.MatchString(value) {
			return "config.to must be an email"
		}
	case "webhook":
		return publicHTTPSProblem(value, "Webhook URL")
	case "slack":
		return publicHTTPSProblem(value, "Slack webhook URL")
	}
	return ""
}

// publicHTTPSProblem mirrors the platform's assertPublicHttpsUrl SSRF guard
// (integrations/safe-url.ts). The fake cannot resolve DNS: names that would
// resolve to a private address (localhost, *.localhost, *.local, *.internal)
// or not at all (single-label names) are refused by name instead.
func publicHTTPSProblem(raw, label string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return label + " is not a valid URL."
	}
	if u.Scheme != "https" {
		return label + " must use HTTPS."
	}
	if u.User != nil {
		return label + " must not embed credentials."
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if isPrivateIP(ip) {
			return fmt.Sprintf("%s must point at a public address, not %s.", label, host)
		}
		return ""
	}
	switch {
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return fmt.Sprintf("%s resolves to a private address (127.0.0.1), which this server will not call.", label)
	case strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, "."):
		return fmt.Sprintf("%s host %q could not be resolved.", label, host)
	}
	return ""
}

var privateNets = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/3"), netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("ff00::/8"),
}

// isPrivateIP reports whether addr is private, loopback, link-local or
// otherwise reserved (IPv4-mapped IPv6 addresses included).
func isPrivateIP(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, p := range privateNets {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
