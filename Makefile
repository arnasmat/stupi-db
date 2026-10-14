GOLANGCI_LINT_VERSION := v2.14.0

.PHONY: lint test tidy fmt tools

lint:
	@if [ -z "$$(git ls-files --cached --others --exclude-standard -- '*.go')" ]; then echo "no Go files, skipping"; else golangci-lint run ./...; fi

test:
	@if [ -z "$$(git ls-files --cached --others --exclude-standard -- '*.go')" ]; then echo "no Go files, skipping"; else go test -race -count=1 ./...; fi

tidy:
	go mod tidy && test -z "$$(git status --porcelain go.mod go.sum)"

fmt:
	golangci-lint fmt ./...

tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
