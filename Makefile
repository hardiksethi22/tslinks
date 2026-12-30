APP ?= tslinks
IMAGE ?= ghcr.io/hardiksethi22/$(APP):latest
BIN := bin/$(APP)

.PHONY: build test lint dev docker clean

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/$(APP)

test:
	go test -race -count=1 ./...

lint:
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run; fi

dev:
	go run ./cmd/$(APP) --listen-dev 127.0.0.1:8081

docker:
	docker build -t $(IMAGE) .

clean:
	rm -rf bin
