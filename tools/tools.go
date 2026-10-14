//go:build generate

// Package tools pins the code generators of the provider in their own module,
// so tfplugindocs' large dependency tree stays out of the provider's go.mod.
//
// Run from this directory: `go generate ./...` (or `make generate` at the root).
// Both steps need a `terraform` binary on PATH.
package tools

import (
	_ "github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs"
)

// Format the examples, which tfplugindocs embeds in the documentation.
//go:generate terraform fmt -recursive ../examples/

// Generate docs/ from the provider schemas, templates/ and examples/.
//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-dir .. --provider-name mihari --rendered-provider-name Mihari
