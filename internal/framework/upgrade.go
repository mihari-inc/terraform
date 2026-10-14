package framework

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// UpgradeGuideURL documents the v1 → v2 migration.
const UpgradeGuideURL = "https://registry.terraform.io/providers/mihari-inc/mihari/latest/docs/guides/upgrade-v2"

// V1StateUpgraders refuses state written by provider v1.x.
//
// v1 talked to an API that no longer exists: its IDs do not exist on the
// current platform and its attributes have different names and units. A
// silent upgrade would make the next Read drop the object from state and the
// next apply create a duplicate of an object the user may already have — so
// the safe answer is an explicit error that points at the upgrade guide
// (remove the old state entry, then `import` the object by its new ID).
//
// Resources that kept their v1 type name (mihari_monitor, mihari_heartbeat,
// mihari_status_page) declare `Version: 1` and return this from UpgradeState.
func V1StateUpgraders(typeName string) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {
			StateUpgrader: func(_ context.Context, _ resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				resp.Diagnostics.AddError(
					"State written by mihari provider v1 cannot be upgraded",
					"This "+typeName+" was created by mihari-inc/mihari 1.x, which targeted an API that no longer exists. "+
						"Remove it from the state with the CLI (`terraform state rm '"+typeName+".<name>'`; step 3 of the "+
						"upgrade guide removes every 1.x entry at once) and import the object by its current ID with an "+
						"`import` block. See "+UpgradeGuideURL+".",
				)
			},
		},
	}
}
