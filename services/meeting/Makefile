.PHONY: run build test lint tidy clean

BINARY_NAME=meeting

run:
	@if command -v air >/dev/null 2>&1; then \
		air -c .air.toml; \
	else \
		go run ./cmd/meeting; \
	fi

build:
	CGO_ENABLED=0 go build -o bin/$(BINARY_NAME) ./cmd/meeting

test:
	go test -v -race ./...

lint:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin/ tmp/
