.DEFAULT_GOAL := help
SHELL := /bin/bash

VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
IMAGE     ?= orbitale
BIN_DIR   := bin
LDFLAGS   := -s -w -X main.version=$(VERSION)
AGENT_LDFLAGS := -s -w -X github.com/XAER/orbitale/internal/agent.Version=$(VERSION)

DEV_TOKEN ?= dev-token-0123456789
DEV_DATA  ?= ./.data
DEV_PORT  ?= 8080

export CGO_ENABLED ?= 0

.PHONY: help
help: ## Show this help
	@awk 'BEGIN{FS=":.*##"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# ---------------------------------------------------------------- Setup

.PHONY: deps
deps: web/node_modules ## Install Go and npm dependencies
	go mod download

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

# ----------------------------------------------------------------- Test

.PHONY: test
test: ## Run Go tests
	go test ./...

.PHONY: test-race
test-race: ## Run Go tests with the race detector (needs CGO)
	CGO_ENABLED=1 go test -race ./...

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: typecheck
typecheck: web/node_modules ## Typecheck the UI
	cd web && npm run typecheck

.PHONY: check
check: vet typecheck test ## vet + typecheck + tests

.PHONY: test-docker
test-docker: ## Run the CI test stage in Docker
	docker build --target test .

# ---------------------------------------------------------------- Build

.PHONY: web
web: web/node_modules ## Build the UI into web/dist
	cd web && npm run build

.PHONY: build
build: web build-server build-agent ## Build UI, server and agent into ./bin

.PHONY: build-server
build-server: ## Build the server binary (needs web/dist)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/orbitale ./cmd/orbitale

.PHONY: build-agent
build-agent: ## Build the agent binary
	go build -trimpath -ldflags "$(AGENT_LDFLAGS)" -o $(BIN_DIR)/orbitale-agent ./cmd/orbitale-agent

.PHONY: docker
docker: ## Build the Docker image
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf $(BIN_DIR) web/dist/*
	@touch web/dist/.gitkeep

# ------------------------------------------------------------------ Dev

.PHONY: dev
dev: web/node_modules ## Run server + agent + UI hot reload (Ctrl+C stops all)
	@mkdir -p $(DEV_DATA)
	@trap 'echo; echo "Stopping..."; kill 0' INT TERM EXIT; \
	ORBITALE_LISTEN=:$(DEV_PORT) ORBITALE_DATA_DIR=$(DEV_DATA) ORBITALE_AGENT_TOKEN=$(DEV_TOKEN) \
		go run ./cmd/orbitale & \
	sleep 2; \
	ORBITALE_SERVER=http://localhost:$(DEV_PORT) ORBITALE_TOKEN=$(DEV_TOKEN) \
		go run ./cmd/orbitale-agent & \
	(cd web && npm run dev) & \
	echo "UI: http://localhost:5173   API: http://localhost:$(DEV_PORT)"; \
	wait

.PHONY: run-server
run-server: ## Run only the server
	ORBITALE_LISTEN=:$(DEV_PORT) ORBITALE_DATA_DIR=$(DEV_DATA) ORBITALE_AGENT_TOKEN=$(DEV_TOKEN) go run ./cmd/orbitale

.PHONY: run-agent
run-agent: ## Run only the agent
	ORBITALE_SERVER=http://localhost:$(DEV_PORT) ORBITALE_TOKEN=$(DEV_TOKEN) go run ./cmd/orbitale-agent

.PHONY: dev-ui
dev-ui: web/node_modules ## Run only the Vite dev server
	cd web && npm run dev

.PHONY: reset-data
reset-data: ## Delete the local dev database
	rm -rf $(DEV_DATA)

# ------------------------------------------------------------------ Git

.PHONY: status
status: ## git status (short) + branch
	@git status -sb

.PHONY: diff
diff: ## Show unstaged and staged changes
	@git --no-pager diff --stat; git --no-pager diff --cached --stat

.PHONY: log
log: ## Last 15 commits, graph
	@git --no-pager log --oneline --graph --decorate -n 15

.PHONY: pull
pull: ## Pull with rebase
	git pull --rebase

.PHONY: push
push: ## Push the current branch
	git push -u origin HEAD

.PHONY: commit
commit: ## Commit all changes: make commit m="message"
	@test -n "$(m)" || { echo 'usage: make commit m="message"'; exit 1; }
	git add -A
	git commit -m "$(m)"

.PHONY: save
save: check commit ## Run checks, then commit: make save m="message"

.PHONY: branch
branch: ## Create and switch to a branch: make branch n=feat/x
	@test -n "$(n)" || { echo 'usage: make branch n=name'; exit 1; }
	git switch -c $(n)

.PHONY: tag
tag: ## Create and push a tag: make tag v=v0.1.0
	@test -n "$(v)" || { echo 'usage: make tag v=v0.1.0'; exit 1; }
	git tag -a $(v) -m "$(v)"
	git push origin $(v)
