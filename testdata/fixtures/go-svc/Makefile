GOLANGCI ?= golangci-lint

.PHONY: lint gen test build

lint:
	$(GOLANGCI) run ./...

gen:
	go generate ./...
	mockgen -source=internal/store/store.go -destination=internal/store/mock.go
	sqlc generate
	buf generate

test:
	go test -race ./...

build:
	CGO_ENABLED=0 go build -o bin/api ./cmd/api
	./bin/api --help
