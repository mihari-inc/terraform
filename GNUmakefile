default: fmt lint test build

# Terraform version used by `make testacc-local` style runs and doc generation.
TF_VERSION ?= 1.16.4

build:
	go build -v ./...

# Installs the binary into $GOPATH/bin. Point Terraform at it with a
# dev_overrides block in ~/.terraformrc (see README.md → Local development).
install: build
	go install -v ./...

lint:
	golangci-lint run

fmt:
	gofmt -s -w -e .
	terraform fmt -recursive ./examples/

# Unit tests + Terraform-level tests against the in-process fake API.
# Needs a `terraform` binary on PATH (or TF_ACC_TERRAFORM_PATH).
test:
	go test -race -cover -count=1 -timeout=15m ./...

# The same tests against a real Mihari platform. Requires:
#   MIHARI_API_URL, MIHARI_API_TOKEN       (an API token of a TEST organization)
#   MIHARI_ACC_USER_EMAIL[, _2]            (active members used as targets)
testacc:
	TF_ACC=1 go test -count=1 -timeout=60m -v ./...

# Regenerates docs/ from the schemas, templates/ and examples/.
generate:
	cd tools && go generate ./...

docs: generate

.PHONY: default build install lint fmt test testacc generate docs
