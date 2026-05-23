REGISTRY  := registry.starnix.net/library/call_weather
GIT_TAG   := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
IMAGE     := $(REGISTRY):$(GIT_TAG)
LATEST    := $(REGISTRY):latest
CONFIG    ?= configs/config.yaml

.PHONY: all build test docker push run tidy lint

all: build

build: tidy
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/call_weather ./cmd/call_weather

test:
	go test -race ./...

tidy:
	go mod tidy

docker:
	docker build \
		--tag $(IMAGE) \
		--tag $(LATEST) \
		.
	@echo "Built $(IMAGE)"

push: docker
	docker push $(IMAGE)
	docker push $(LATEST)
	@echo "Pushed $(IMAGE) and $(LATEST)"

run: docker
	docker run --rm \
		--network host \
		--name call_weather \
		-v "$$(pwd)/$(CONFIG):/etc/call_weather/config.yaml:ro" \
		$(LATEST)

lint:
	@which golangci-lint >/dev/null 2>&1 || (echo "golangci-lint not found; skipping" && exit 0)
	golangci-lint run ./...
