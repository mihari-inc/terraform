# Terraform Provider for Mihari

Manage a [Mihari](https://mihari.io) organization as code: uptime monitors and heartbeats, escalation policies,
on-call schedules, notification channels, status pages, telemetry sources and error-tracking applications.

- Registry: [`mihari-inc/mihari`](https://registry.terraform.io/providers/mihari-inc/mihari/latest/docs)
- Upgrading from 1.x: [upgrade guide](templates/guides/upgrade-v2.md) — 1.x targets an API that no longer exists.

```terraform
terraform {
  required_providers {
    mihari = {
      source  = "mihari-inc/mihari"
      version = "~> 2.0"
    }
  }
}

provider "mihari" {} # MIHARI_API_TOKEN=mih_live_…

resource "mihari_monitor" "api" {
  name   = "API"
  type   = "http"
  target = "https://api.example.com/health"
}
```

See [`examples/complete/main.tf`](examples/complete/main.tf) for a monitor that pages an on-call rotation and is shown
on a public status page.

## Where this code lives

This directory is the source of truth, inside the Mihari monorepo (`packages/terraform-provider`). It is mirrored,
append-only, to [github.com/mihari-inc/terraform-provider-mihari](https://github.com/mihari-inc/terraform-provider-mihari)
by the `mirror:terraform-provider` CI job (`ci/mirror.yml`, `ci/lib/mirror.sh`): the Terraform Registry only reads
GitHub releases of a repository named `terraform-provider-<name>`. Do not push to the GitHub repository directly.

The provider drives the platform's `/v1` configuration API (`apps/platform`, controllers `*-api.controller.ts`, rate
limit 300 requests/min per token). The OpenAPI document is served at `https://platform.mihari.io/api/docs`.

## Layout

```
main.go                         serves the provider (registry.terraform.io/mihari-inc/mihari)
internal/client/                HTTP client: auth, JSON, NestJS error decoding, retries (429 Retry-After, 502/503/504)
internal/framework/             provider configuration + shared schema/state helpers
internal/provider/              assembly of every service package
internal/services/<domain>/     resources, data sources and API calls of one domain
internal/services/<domain>/<domain>fake/   in-memory mirror of the domain's /v1 API, for tests
internal/acctest/               test harness (fake API core, provider factories, real-API mode)
examples/                       HCL embedded in the documentation (tfplugindocs layout)
templates/                      documentation templates (index, guides)
docs/                           GENERATED — `make generate`, never edit by hand
tools/                          separate Go module pinning tfplugindocs
```

## Development

Requirements: Go (see `go.mod`; `GOTOOLCHAIN=auto` downloads it), Terraform ≥ 1.11 on `PATH`
(write-only attributes), and [golangci-lint](https://golangci-lint.run) v2 for `make lint`.

```shell
make test       # unit + Terraform-level tests against the in-process fake API (no network, no token)
make lint
make generate   # terraform fmt examples/ + regenerate docs/ — commit the result
make install    # go install the binary into $GOPATH/bin
```

### How the tests work

Every resource test runs the real `terraform` binary through `terraform-plugin-testing`: create, plan-empty, import
with state verification, in-place updates, clearing optional attributes, drift after an out-of-band deletion. By
default the provider talks to a **fake `/v1` API** started in-process (`internal/acctest`, `<domain>fake` packages).
The fakes are a second, independent reading of the API contract — same defaults, normalizations, `400`/`404`/`409`
answers — so a field mapped to the wrong JSON key, a default that does not round-trip or a value the API would
normalize all fail in CI, not in a user's `terraform apply`.

The same test cases run against a **real platform** when `TF_ACC=1` is set together with `MIHARI_API_URL` and
`MIHARI_API_TOKEN`. Use a dedicated test organization on the Platform plan: the tests create, update and delete real
objects (monitors run real checks against `example.com`).

```shell
export MIHARI_API_URL=http://127.0.0.1:3000          # a local platform, or a staging one
export MIHARI_API_TOKEN=mih_live_…                     # token of the TEST organization
export MIHARI_ACC_USER_EMAIL=demo@mihari.io            # an active member (escalation target, participant)
export MIHARI_ACC_USER_EMAIL_2=…                       # optional second member
export MIHARI_ACC_PAID_FEATURES=1                      # the org is on Platform: also test billed add-ons
make testacc
```

Tests that rely on data only the fake has (seeded invitations, cross-domain references inside a single domain
package) skip themselves in real mode; `internal/provider`'s integration test covers the cross-domain references
against the real API. Every test destroys what it creates (`CheckDestroy` verifies it with the API).

### Trying a local build with Terraform

```shell
make install
cat >> ~/.terraformrc <<'EOF'
provider_installation {
  dev_overrides {
    "mihari-inc/mihari" = "/Users/<you>/go/bin"
  }
  direct {}
}
EOF
```

With `dev_overrides`, skip `terraform init` and run `terraform plan` directly.

## Releasing

One-time prerequisites (GitLab project settings, owner action):

- **Protected tags**: a rule matching `terraform-provider/v*` (or `*/v*`), creation allowed to Maintainers. Protected
  CI variables only reach pipelines of protected branches or protected tags: without the rule, the tag pipeline has no
  `MIRROR_GITHUB_TOKEN` and nothing is published.
- **`MIRROR_GITHUB_TOKEN`** (masked + protected): a fine-grained PAT whose repository list includes
  `mihari-inc/terraform-provider-mihari`, with **Contents: write** and **Workflows: write** (GitHub refuses a push that
  changes `.github/workflows/` without the latter).
- The legacy GitLab project `uptime1984827/monorepo` still has a `sync-terraform-provider` job that force-pushes to
  the GitHub repository: archive that project (or delete its `GITHUB_TOKEN` variable) before the first v2 sync.

Release steps:

1. Merge to `main` in the monorepo. The pipeline runs `test:terraform-provider`, `lint:terraform-provider`,
   `prodcheck:terraform-provider` (GoReleaser snapshot of the exact release archives, installed by a blank consumer
   through a filesystem mirror) and `mirror:terraform-provider` (pushes a sync commit to GitHub `main`).
2. Once that pipeline is green, tag **the same commit** in GitLab: `git tag terraform-provider/v2.0.0 <sha> && git push origin terraform-provider/v2.0.0`.
3. The tag pipeline re-runs `test:terraform-provider` and `lint:terraform-provider` on the tagged commit, then pushes the stripped tag `v2.0.0` to GitHub, whose `release.yml` workflow builds and signs the
   release with GoReleaser (GPG key `7D3CA77EA78C050B`, org secrets `GPG_PRIVATE_KEY` / `GPG_PASSPHRASE`). The
   registry ingests it a few minutes later.

A version the registry has ingested is immutable: a fix is a new patch version, never a moved tag. Record every
change in [CHANGELOG.md](CHANGELOG.md).

## License

[MPL-2.0](LICENSE)
