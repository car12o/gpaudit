# Major versions only: deps installs the latest release of each, and a major bump is a deliberate change.
GOLANGCI_LINT_VERSION := v2
GOVULNCHECK_VERSION := v1

# vet compiles the integration tests too, as lint does through .golangci.yml; test leaves them out because they need exiftool.
TAGS := integration

.PHONY: check deps fmt generate vet lint test test-integration vuln

check: vet lint test

deps:
	go mod download
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

fmt:
	golangci-lint fmt

generate:
	go generate ./...

vet:
	go vet -tags=$(TAGS) ./...

lint:
	golangci-lint run ./...

test:
	go test -race ./...

test-integration:
	go test -race -tags=$(TAGS) ./...

vuln:
	govulncheck ./...
