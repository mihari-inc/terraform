package provider

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// v1State holds 1.x entries at every kind of address a configuration can
// produce (plain, for_each, count, inside a module instance) next to an
// entry of another provider that must survive.
const v1State = `{
  "version": 4,
  "terraform_version": "1.9.0",
  "serial": 1,
  "lineage": "8d2f8c4e-3b7a-4f0e-9c61-5a2b7d9e1f00",
  "outputs": {},
  "resources": [
    {"mode": "managed", "type": "mihari_monitor", "name": "plain",
     "provider": "provider[\"registry.terraform.io/mihari-inc/mihari\"]",
     "instances": [{"schema_version": 0, "attributes": {"id": "1"}}]},
    {"mode": "managed", "type": "mihari_monitor", "name": "this",
     "provider": "provider[\"registry.terraform.io/mihari-inc/mihari\"]",
     "instances": [
       {"index_key": "api", "schema_version": 0, "attributes": {"id": "2"}},
       {"index_key": "web site", "schema_version": 0, "attributes": {"id": "3"}}
     ]},
    {"mode": "managed", "type": "mihari_heartbeat", "name": "nightly",
     "provider": "provider[\"registry.terraform.io/mihari-inc/mihari\"]",
     "instances": [{"index_key": 0, "schema_version": 0, "attributes": {"id": "4"}}]},
    {"module": "module.team[\"payments\"]", "mode": "managed", "type": "mihari_status_page", "name": "page",
     "provider": "provider[\"registry.terraform.io/mihari-inc/mihari\"]",
     "instances": [{"schema_version": 0, "attributes": {"id": "5"}}]},
    {"mode": "managed", "type": "terraform_data", "name": "keep",
     "provider": "provider[\"terraform.io/builtin/terraform\"]",
     "instances": [{"schema_version": 0, "attributes": {"id": "6"}}]}
  ],
  "check_results": null
}
`

// terraformBinary finds the Terraform CLI the acceptance tests use.
func terraformBinary(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("TF_ACC_TERRAFORM_PATH"); p != "" {
		return p
	}
	p, err := exec.LookPath("terraform")
	if err != nil {
		t.Skip("needs a terraform binary on PATH (or TF_ACC_TERRAFORM_PATH)")
	}
	return p
}

// stateRmCommand returns the shell command of step 3 of the upgrade guide.
func stateRmCommand(t *testing.T, guide string) string {
	t.Helper()
	raw, err := os.ReadFile(guide)
	if err != nil {
		t.Fatalf("reading %s: %v", guide, err)
	}
	_, step, found := strings.Cut(string(raw), "\n## 3.")
	step, _, _ = strings.Cut(step, "\n## ")
	_, block, inBlock := strings.Cut(step, "```shell\n")
	command, _, closed := strings.Cut(block, "```")
	if !found || !inBlock || !closed {
		t.Fatalf("%s: no shell block in step 3", guide)
	}
	return strings.TrimSpace(command)
}

// Step 3 of the upgrade guide must remove every 1.x entry, including
// for_each instances whose addresses hold quotes and spaces, and nothing
// else. The guide is the only way out of the v1-state error.
func TestUpgradeGuide_stateRmRemovesEveryV1Entry(t *testing.T) {
	tf := terraformBinary(t)
	for _, guide := range []string{"../../templates/guides/upgrade-v2.md", "../../docs/guides/upgrade-v2.md"} {
		t.Run(filepath.Base(filepath.Dir(filepath.Dir(guide))), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "terraform.tfstate"), []byte(v1State), 0o600); err != nil {
				t.Fatal(err)
			}
			env := append(os.Environ(), "PATH="+filepath.Dir(tf)+string(os.PathListSeparator)+os.Getenv("PATH"),
				"TF_IN_AUTOMATION=1", "NO_COLOR=1")

			run := exec.Command("sh", "-c", stateRmCommand(t, guide))
			run.Dir, run.Env = dir, env
			if out, err := run.CombinedOutput(); err != nil {
				t.Fatalf("step 3 failed: %v\n%s", err, out)
			}

			list := exec.Command(tf, "state", "list")
			list.Dir, list.Env = dir, env
			out, err := list.CombinedOutput()
			if err != nil {
				t.Fatalf("terraform state list: %v\n%s", err, out)
			}
			left := slices.DeleteFunc(strings.Split(string(out), "\n"), func(s string) bool { return s == "" })
			if !slices.Equal(left, []string{"terraform_data.keep"}) {
				t.Errorf("state after step 3 = %q, want only terraform_data.keep", left)
			}
		})
	}
}
