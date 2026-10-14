package framework

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// The v1-state error is the only guidance a user gets: it must point at what
// works. A `removed` block does not (Terraform upgrades the state of the
// instance it forgets, and the upgrade fails again); `terraform state rm` does.
func TestV1StateUpgraders_pointsToStateRm(t *testing.T) {
	upgrader, ok := V1StateUpgraders("mihari_monitor")[0]
	if !ok || upgrader.StateUpgrader == nil {
		t.Fatal("no upgrader for schema version 0")
	}
	var resp resource.UpgradeStateResponse
	upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{}, &resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("diagnostics = %v, want exactly one error", resp.Diagnostics)
	}
	d := resp.Diagnostics.Errors()[0]
	if d.Summary() != "State written by mihari provider v1 cannot be upgraded" {
		t.Errorf("summary = %q", d.Summary())
	}
	detail := d.Detail()
	for _, want := range []string{"terraform state rm 'mihari_monitor.<name>'", "import", UpgradeGuideURL} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail does not mention %q:\n%s", want, detail)
		}
	}
	if strings.Contains(detail, "`removed`") || strings.Contains(detail, "removed block") {
		t.Errorf("detail suggests a `removed` block, which fails with this same error:\n%s", detail)
	}
}
