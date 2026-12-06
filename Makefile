.PHONY: fmt
fmt:
	go tool golangci-lint fmt

.PHONY: test
test:
	go test ./... -cover -coverprofile=coverage.out && go tool cover -func=coverage.out

.PHONY: lint
lint:
	go tool golangci-lint run

# Same checks as the PR workflow: vet, lint, and tests with the race detector.
.PHONY: check
check:
	go vet ./...
	go tool golangci-lint run
	go test -race ./...
