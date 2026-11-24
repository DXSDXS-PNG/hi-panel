.PHONY: build test vet fmt dev dist clean check

VERSION ?= 0.1.0
LDFLAGS := -s -w -X main.Version=$(VERSION)
GO ?= go

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/hello-panel ./cmd/panel

console:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/hello-panel-console ./cmd/console

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal web

check: fmt vet test

dev:
	HELLO_PANEL_WEB_DIR=$(CURDIR)/web/static $(GO) run ./cmd/panel serve -config .dev/config.json

dist:
	VERSION=$(VERSION) bash scripts/build.sh

clean:
	rm -rf bin dist
