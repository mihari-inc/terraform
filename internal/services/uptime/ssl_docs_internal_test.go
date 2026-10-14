package uptime

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
)

// oldSSLClaims are the ways the docs used to promise that a certificate
// inside the threshold takes the monitor down (and so pages someone).
var oldSSLClaims = regexp.MustCompile(`(?i)report the monitor down|goes down|down \d+ days before`)

// Inside ssl_expiry_threshold_days the SSL probe reports the monitor
// degraded: visible on status pages, but no incident is opened and nobody is
// paged. Only an expired or untrusted certificate takes it down. The
// resource, the data source and the example must say so.
func TestSSLExpiryThreshold_documentedAsDegraded(t *testing.T) {
	ctx := context.Background()
	rs := resourceSchema(t, NewMonitorResource())
	var ds datasource.SchemaResponse
	NewMonitorDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	if ds.Diagnostics.HasError() {
		t.Fatal(ds.Diagnostics)
	}

	texts := map[string]string{
		"resource attribute":    rs.Schema.Attributes["ssl_expiry_threshold_days"].GetMarkdownDescription(),
		"data source attribute": ds.Schema.Attributes["ssl_expiry_threshold_days"].GetMarkdownDescription(),
		"example comment":       exampleComment(t, "../../../examples/resources/mihari_monitor/resource.tf", `resource "mihari_monitor" "certificate"`),
	}
	for where, text := range texts {
		if !strings.Contains(text, "degraded") || !strings.Contains(text, "expired") {
			t.Errorf("%s does not say the monitor is degraded inside the threshold and down once expired: %q", where, text)
		}
		if oldSSLClaims.MatchString(text) {
			t.Errorf("%s promises the monitor goes down before the certificate expires: %q", where, text)
		}
	}
}

// exampleComment returns the comment lines right above the line block in
// the example file.
func exampleComment(t *testing.T, file, block string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	before, _, found := strings.Cut(string(raw), block)
	if !found {
		t.Fatalf("%s has no %s", file, block)
	}
	lines := strings.Split(strings.TrimRight(before, "\n"), "\n")
	var comment []string
	for i := len(lines) - 1; i >= 0 && strings.HasPrefix(lines[i], "#"); i-- {
		comment = append([]string{strings.TrimSpace(strings.TrimPrefix(lines[i], "#"))}, comment...)
	}
	return strings.Join(comment, " ")
}
