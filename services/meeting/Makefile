.PHONY: run build test lint tidy clean

BINARY_NAME=meeting

run:
	go run ./cmd/meeting

build:
	CGO_ENABLED=0 go build -o bin/$(BINARY_NAME) ./cmd/meeting

test:
	go test -v -race ./...

lint:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin/

