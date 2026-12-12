# Major versions only: deps installs the latest release of each, and a major bump is a deliberate change.
GOLANGCI_LINT_VERSION := v2
GOVULNCHECK_VERSION := v1

# Comma-separated test-only build tags, none with a !tag counterpart: vet and lint cover them, test skips them.
TAGS := integration

.PHONY: check deps fmt generate vet lint test test-integration vuln

check: vet lint test-integration vuln

deps:
	go mod download
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

fmt:
	golangci-lint fmt

generate:
	go generate ./...

vet:
	go vet -tags="$(TAGS)" ./...

lint:
	golangci-lint run --build-tags="$(TAGS)" ./...

test:
	go test -race ./...

test-integration:
	go test -race -count=1 -tags="$(TAGS)" ./...

vuln:
	govulncheck ./...
