.PHONY: dev-api dev-web build-web build build-go build-win clean test

APP_NAME := devgent-box
BIN_DIR := bin

build-web:
	cd web && pnpm install --frozen-lockfile || pnpm install
	cd web && pnpm build

build: build-web
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/$(APP_NAME) ./cmd/devgent-box

build-go:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/$(APP_NAME) ./cmd/devgent-box

build-win:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui -s -w" -o $(BIN_DIR)/$(APP_NAME).exe ./cmd/devgent-box

test:
	CGO_ENABLED=0 go test ./...

dev-api:
	go run ./cmd/devgent-box serve --addr 127.0.0.1:7420

dev-web:
	cd web && pnpm dev

clean:
	rm -rf $(BIN_DIR) web/dist/*
	touch web/dist/.gitkeep
