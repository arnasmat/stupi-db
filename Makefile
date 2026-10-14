.PHONY: lint test tidy fmt

lint:
	@if [ -z "$$(git ls-files '*.go')" ]; then echo "no Go files, skipping"; else golangci-lint run ./...; fi

test:
	@if [ -z "$$(git ls-files '*.go')" ]; then echo "no Go files, skipping"; else go test -race -count=1 ./...; fi

tidy:
	go mod tidy && test -z "$$(git status --porcelain go.mod go.sum)"

fmt:
	gofumpt -w .
