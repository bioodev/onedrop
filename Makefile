BIN := bin/onedrop
LDFLAGS := -s -w -X main.version=$(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test vet smoke run docker clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) .

test:
	go test ./...

vet:
	go vet ./...

smoke: build
	bash scripts/smoke.sh

run: build
	ONEDROP_TOKEN=$${ONEDROP_TOKEN:-dev} ./$(BIN) serve

docker:
	docker build -t onedrop:dev .

clean:
	rm -rf bin
