.PHONY: dev-api dev-web build-web build build-go build-win clean test

APP_NAME := devgent-box
BIN_DIR := bin
VERSION ?= $(shell v=$$(git describe --tags --exact-match 2>/dev/null); if [ -n "$$v" ]; then echo "$${v#v}"; else echo "2.1.0-dev"; fi)
LDFLAGS := -s -w -X main.appVersion=$(VERSION)

build-web:
	cd web && pnpm install --frozen-lockfile || pnpm install
	cd web && pnpm build

build: build-web
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME) ./cmd/devgent-box

build-go:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME) ./cmd/devgent-box

build-win:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui $(LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME).exe ./cmd/devgent-box

test:
	CGO_ENABLED=0 go test ./...

dev-api:
	go run ./cmd/devgent-box serve --addr 127.0.0.1:7420

dev-web:
	cd web && pnpm dev

clean:
	rm -rf $(BIN_DIR) web/dist/*
	touch web/dist/.gitkeep
