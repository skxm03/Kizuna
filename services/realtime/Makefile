.PHONY: run build test lint tidy clean

BINARY_NAME=realtime

run:
	go run ./cmd/realtime

build:
	CGO_ENABLED=0 go build -o bin/$(BINARY_NAME) ./cmd/realtime

test:
	go test -v -race ./...

lint:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin/

