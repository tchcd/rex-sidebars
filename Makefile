.PHONY: build test lint

build:
	go build -trimpath -o bin/ ./cmd/...

test:
	go test -race ./...

lint:
	golangci-lint run
