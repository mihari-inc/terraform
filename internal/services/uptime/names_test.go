package uptime_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mihari-inc/terraform-provider-mihari/internal/acctest"
)

// Names are limited to 255 characters, not bytes: 140 accented characters
// (about 280 bytes) are valid, 256 characters are not.
func TestUptime_nameLengthInCharacters(t *testing.T) {
	env := newEnv(t)
	monitor, heartbeat := acctest.AccentedName("mon", 140), acctest.AccentedName("hb", 140)
	tooLong := acctest.AccentedName("long", 256)
	tooLongErr := expectError(`UTF-8 character count must be between 1 and 255, got: 256`)

	env.Test(resource.TestCase{
		CheckDestroy: checkDestroyed(env),
		Steps: []resource.TestStep{
			{Config: monitorMinimal(tooLong), PlanOnly: true, ExpectError: tooLongErr},
			{Config: heartbeatConfig(tooLong, "0 3 * * *"), PlanOnly: true, ExpectError: tooLongErr},
			{
				Config: monitorMinimal(monitor) + heartbeatConfig(heartbeat, "0 3 * * *"),
				ConfigStateChecks: []statecheck.StateCheck{
					expectMonitor("name", knownvalue.StringExact(monitor)),
					statecheck.ExpectKnownValue(heartbeatAddr, tfjsonpath.New("name"), knownvalue.StringExact(heartbeat)),
				},
			},
		},
	})
}
