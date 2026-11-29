# ─────────────────────────────────────────────────────────────────────────────
# RecoverX Makefile
# ─────────────────────────────────────────────────────────────────────────────

COMPOSE_FILE := deploy/docker-compose.yml
BACKEND_DIR  := backend
FRONTEND_DIR := frontend

# Default goal
.DEFAULT_GOAL := help

# ─── Help ─────────────────────────────────────────────────────────────────────
# Auto-document targets by parsing ## comments (marmelab style)
.PHONY: help
help: ## Show this help message
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ─── Docker Compose ───────────────────────────────────────────────────────────
.PHONY: up
up: ## Start all services in detached mode
	docker compose -f $(COMPOSE_FILE) --env-file .env up -d --build

.PHONY: down
down: ## Stop and remove all containers
	docker compose -f $(COMPOSE_FILE) down

.PHONY: restart
restart: down up ## Restart all services

.PHONY: logs
logs: ## Tail logs from all services (Ctrl-C to stop)
	docker compose -f $(COMPOSE_FILE) logs -f

# ─── Build ────────────────────────────────────────────────────────────────────
.PHONY: build
build: ## Build backend binary locally (requires Go ≥ 1.22)
	cd $(BACKEND_DIR) && \
		CGO_ENABLED=0 GOOS=linux go build -ldflags='-w -s' -o ../recoverx ./cmd/recoverx

# ─── Test ─────────────────────────────────────────────────────────────────────
.PHONY: test
test: ## Run all Go tests with race detector
	cd $(BACKEND_DIR) && go test -race -coverprofile=../coverage.out ./...
	go tool cover -func=coverage.out

# ─── Replication Verification ─────────────────────────────────────────────────
.PHONY: repl-verify
repl-verify: ## Run streaming replication verification across primary and standbys
	bash scripts/replication/verify_replication.sh

.PHONY: repl-lag
repl-lag: ## Measure replication lag in bytes and seconds
	bash scripts/replication/measure_lag.sh

.PHONY: repl-restart-test
repl-restart-test: ## Test replica stop, outage writes, and replication resumption
	bash scripts/replication/test_replica_restart.sh

# ─── Backup & Recovery ────────────────────────────────────────────────────────
.PHONY: backup-full
backup-full: ## Trigger a full database backup via pgBackRest
	bash scripts/backup/backup_full.sh

.PHONY: backup-incr
backup-incr: ## Trigger an incremental database backup via pgBackRest
	bash scripts/backup/backup_incr.sh

.PHONY: backup-verify
backup-verify: ## Verify backup repository integrity and checksums
	bash scripts/backup/verify_backup.sh

.PHONY: restore-test
restore-test: ## Run non-destructive restore test into staging location
	bash scripts/backup/test_restore.sh

.PHONY: test-cluster-all
test-cluster-all: ## Run master replication and backup end-to-end test suite
	bash scripts/test_all_cluster_and_backup.sh

# ─── Code Quality ─────────────────────────────────────────────────────────────
.PHONY: fmt
fmt: ## Format Go source files
	cd $(BACKEND_DIR) && gofmt -w .

.PHONY: lint
lint: ## Run golangci-lint (must be installed: https://golangci-lint.run)
	cd $(BACKEND_DIR) && golangci-lint run ./...

# ─── Cleanup ──────────────────────────────────────────────────────────────────
.PHONY: clean
clean: ## Remove build artefacts and Docker volumes
	rm -f recoverx recoverx.exe coverage.out
	docker compose -f $(COMPOSE_FILE) down -v --remove-orphans

# ─── Frontend ─────────────────────────────────────────────────────────────────
.PHONY: frontend-install
frontend-install: ## Install frontend npm dependencies
	cd $(FRONTEND_DIR) && npm ci

.PHONY: frontend-dev
frontend-dev: ## Start Vite dev server for the frontend
	cd $(FRONTEND_DIR) && npm run dev

# ─── Database Migrations ──────────────────────────────────────────────────────
.PHONY: migrate
migrate: ## Run database migrations via the backend migrate command
	cd $(BACKEND_DIR) && go run ./cmd/recoverx migrate \
		--database-url "$${DATABASE_URL:-postgres://recoverx:recoverx_pass@localhost:5432/recoverx?sslmode=disable}" \
		--migrations-path ./migrations
