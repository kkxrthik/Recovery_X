# RecoverX — Distributed Database Resilience & Automatic Disaster Recovery Platform

> **RecoverX** is a production-grade platform that provides automatic failover, point-in-time recovery, continuous replication monitoring, and distributed coordination for PostgreSQL clusters. It is designed to minimise RTO (Recovery Time Objective) and RPO (Recovery Point Objective) for mission-critical databases.

---

## Table of Contents

- [Architecture](#architecture)
- [Quick Start](#quick-start)
- [Services](#services)
- [API Endpoints](#api-endpoints)
- [Environment Variables](#environment-variables)
- [RecoverX Engine Modules](#recoverx-engine-modules)
- [Make Targets](#make-targets)
- [Local Development (without Docker)](#local-development-without-docker)
- [Testing](#testing)
- [Contributing](#contributing)

---

## Architecture

For a detailed description of every engine module and the overall system design, see [docs/architecture.md](docs/architecture.md).

The architecture diagram lives at [docs/diagrams/architecture.mermaid](docs/diagrams/architecture.mermaid).

```
┌──────────────────────────────────────────────────────────────────────┐
│                         RecoverX Platform                            │
│                                                                      │
│  Frontend (React/Vite) ──► Nginx ──► Backend (Go, :8080)            │
│                                           │                          │
│              ┌────────────────────────────┼──────────────┐           │
│              ▼                            ▼              ▼           │
│   PostgreSQL Primary        3-node etcd cluster    Prometheus        │
│        │                   (distributed lock/      + Grafana         │
│        ▼                    leader election)                         │
│   PostgreSQL Replica                                                 │
│   (streaming replication)                                            │
└──────────────────────────────────────────────────────────────────────┘
```

---

## Quick Start

### Prerequisites

- [Docker Desktop](https://www.docker.com/products/docker-desktop/) ≥ 24
- [Docker Compose](https://docs.docker.com/compose/) (bundled with Docker Desktop)
- GNU Make (optional, for `make` targets)

### 5-Step Setup

```bash
# 1. Clone the repository
git clone https://github.com/your-org/recoverx.git
cd recoverx

# 2. Copy and edit environment variables
cp .env.example .env
# Edit .env — at minimum change JWT_SECRET and all passwords

# 3. Build images and start all services
docker compose -f deploy/docker-compose.yml --env-file .env up -d --build
# or: make up

# 4. Check service health
docker compose -f deploy/docker-compose.yml ps
# All services should show "healthy" or "running"

# 5. Open the frontend
#    UI:         http://localhost
#    Grafana:    http://localhost:3000  (admin / admin_secure_pass)
#    API:        http://localhost:8080/api/v1/health
#    Prometheus: http://localhost:9090
```

> [!IMPORTANT]
> Change **all** default passwords in `.env` before exposing any port to a network.

---

## Services

| Service              | Port(s)        | Description                                      |
|----------------------|----------------|--------------------------------------------------|
| `frontend`           | `80`           | React SPA served by Nginx                        |
| `backend`            | `8080`         | Go REST API — RecoverX engine host               |
| `postgres-primary`   | `5432`         | PostgreSQL 15 primary (read/write)               |
| `postgres-replica`   | `5433`         | PostgreSQL 15 hot-standby replica (read-only)    |
| `etcd1`              | `2379`, `2380` | etcd node 1 — client & peer                      |
| `etcd2`              | `2381`, `2382` | etcd node 2 — client & peer                      |
| `etcd3`              | `2383`, `2384` | etcd node 3 — client & peer                      |
| `prometheus`         | `9090`         | Prometheus metrics collection                    |
| `grafana`            | `3000`         | Grafana dashboards                               |
| `postgres-exporter`  | `9187`         | PostgreSQL Prometheus exporter                   |

---

## API Endpoints

| Method   | Endpoint                        | Description                                      |
|----------|---------------------------------|--------------------------------------------------|
| `GET`    | `/api/v1/health`                | Service liveness and dependency status           |
| `POST`   | `/api/v1/auth/login`            | Authenticate and receive a JWT                   |
| `POST`   | `/api/v1/auth/refresh`          | Refresh an expiring JWT                          |
| `GET`    | `/api/v1/clusters`              | List all monitored PostgreSQL clusters           |
| `POST`   | `/api/v1/clusters`              | Register a new cluster                           |
| `GET`    | `/api/v1/clusters/:id`          | Get cluster details                              |
| `GET`    | `/api/v1/clusters/:id/status`   | Real-time cluster health status                  |
| `POST`   | `/api/v1/clusters/:id/failover` | Trigger a manual failover                        |
| `GET`    | `/api/v1/clusters/:id/replicas` | List replication topology                        |
| `GET`    | `/api/v1/backups`               | List all backups                                 |
| `POST`   | `/api/v1/backups`               | Initiate a new backup                            |
| `POST`   | `/api/v1/recovery/pitr`         | Start a PITR recovery operation                  |
| `GET`    | `/api/v1/audit`                 | Retrieve audit log entries                       |
| `GET`    | `/metrics`                      | Prometheus metrics endpoint (internal)           |

---

## Environment Variables

| Variable                       | Default                                     | Description                                        |
|--------------------------------|---------------------------------------------|----------------------------------------------------|
| `POSTGRES_USER`                | `recoverx`                                  | PostgreSQL superuser name                          |
| `POSTGRES_PASSWORD`            | `recoverx_pass`                             | PostgreSQL superuser password                      |
| `POSTGRES_DB`                  | `recoverx`                                  | PostgreSQL database name                           |
| `POSTGRES_REPLICATION_USER`    | `replicator`                                | Streaming replication role                         |
| `POSTGRES_REPLICATION_PASSWORD`| `repl_pass_secure`                          | Replication role password                          |
| `DATABASE_URL`                 | `postgres://...@postgres-primary:5432/...`  | Full DSN for the backend                           |
| `ETCD_ENDPOINTS`               | `http://etcd1:2379,...`                     | Comma-separated etcd client endpoints              |
| `JWT_SECRET`                   | *(must be changed)*                         | HMAC secret for JWT signing (≥ 32 chars)           |
| `PORT`                         | `8080`                                      | Backend HTTP listen port                           |
| `LOG_LEVEL`                    | `info`                                      | Backend log level (debug/info/warn/error)          |
| `ENVIRONMENT`                  | `development`                               | Runtime environment label                          |
| `MIGRATIONS_PATH`              | `/migrations`                               | Filesystem path to SQL migration files             |
| `GF_SECURITY_ADMIN_USER`       | `admin`                                     | Grafana administrator username                     |
| `GF_SECURITY_ADMIN_PASSWORD`   | `admin_secure_pass`                         | Grafana administrator password                     |
| `PGBACKREST_STANZA`            | `recoverx`                                  | pgBackRest stanza name                             |

---

## RecoverX Engine Modules

| # | Module                        | Package Path                        | Status       | Description                                                        |
|---|-------------------------------|-------------------------------------|--------------|--------------------------------------------------------------------|
| 1 | Cluster Management            | `internal/cluster`                  | In Progress  | Registers and manages PostgreSQL cluster topology in etcd          |
| 2 | PostgreSQL Connection Pool    | `internal/postgres`                 | Implemented  | pgx-based connection pool with health-aware routing                |
| 3 | Replication Monitoring        | `internal/replication`              | In Progress  | Tracks WAL lag, replication slots, and standby states              |
| 4 | Health Monitoring             | `internal/health`                   | Implemented  | Periodic heartbeat checks against primary and replicas             |
| 5 | Failure Detection             | `internal/detection`                | In Progress  | Consensus-based failure detection with configurable thresholds     |
| 6 | Distributed Coordination      | `internal/coordination`             | In Progress  | etcd-backed distributed locks and leader election                  |
| 7 | Fencing                       | `internal/fencing`                  | Stubbed      | STONITH / fencing tokens to prevent split-brain                    |
| 8 | Failover Orchestration        | `internal/failover`                 | In Progress  | Automated and manual failover workflow with rollback support        |
| 9 | Backup Management             | `internal/backup`                   | Stubbed      | pgBackRest wrapper for full/differential/incremental backups        |
|10 | Point-in-Time Recovery        | `internal/pitr`                     | Stubbed      | PITR target calculation and restore orchestration                  |
|11 | Recovery Orchestration        | `internal/recovery`                 | Stubbed      | Coordinates multi-step recovery sequences                          |
|12 | Consistency Verification      | `internal/consistency`              | Stubbed      | Post-failover data consistency checks via checksums                |
|13 | Reliability Benchmarking      | `internal/reliability`              | Stubbed      | Synthetic workload injection for SLA verification                  |
|14 | Authentication & Authorization| `internal/auth`                     | Implemented  | JWT-based authn + RBAC authz middleware                            |
|15 | Audit Logging                 | `internal/audit`                    | Implemented  | Structured audit trail of all state-changing operations            |
|16 | Notifications                 | `internal/notifications`            | Stubbed      | Webhook, Slack, and email alerting on cluster events               |

---

## Make Targets

| Target             | Description                                           |
|--------------------|-------------------------------------------------------|
| `make help`        | Print all targets with descriptions                   |
| `make up`          | Build images and start all services (detached)        |
| `make down`        | Stop and remove all containers                        |
| `make restart`     | `down` then `up`                                      |
| `make logs`        | Tail logs from all running services                   |
| `make build`       | Compile the Go backend binary locally                 |
| `make test`        | Run Go tests with race detector and coverage          |
| `make fmt`         | Run `gofmt` on all Go source files                    |
| `make lint`        | Run `golangci-lint`                                   |
| `make clean`       | Remove build artefacts and Docker volumes             |
| `make frontend-install` | Install frontend npm dependencies               |
| `make frontend-dev`| Start the Vite dev server                             |
| `make migrate`     | Apply database migrations                             |

---

## Local Development (without Docker)

### Backend

```bash
# Prerequisites: Go ≥ 1.22, PostgreSQL 15, etcd
cd backend

# Copy and configure environment
cp ../.env.example ../.env
export $(grep -v '^#' ../.env | xargs)

# Download dependencies
go mod download

# Run migrations
go run ./cmd/recoverx migrate

# Start the backend
go run ./cmd/recoverx serve
```

The API will be available at `http://localhost:8080`.

### Frontend

```bash
cd frontend

# Install dependencies
npm ci

# Start the Vite development server
npm run dev
```

The dev server proxies `/api/*` to `http://localhost:8080` via `vite.config.ts`.

---

## Testing

```bash
# Run all backend unit and integration tests
make test

# Run with verbose output
cd backend && go test -v -race ./...

# Run a specific package
cd backend && go test -v ./internal/health/...

# View HTML coverage report
go tool cover -html=coverage.out
```

> [!TIP]
> Integration tests require a running PostgreSQL and etcd instance.  
> Use `make up` to start the dependencies before running integration tests.

---

## Contributing

1. **Fork** the repository and create your branch from `main`.
2. **Write tests** for every new behaviour.
3. **Run** `make fmt && make lint && make test` — all must pass.
4. **Commit** using [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, etc.).
5. **Open a Pull Request** — describe the motivation and link any related issues.

### Code Style

- Go: standard `gofmt` formatting + `golangci-lint` with the project's `.golangci.yml`.
- TypeScript/React: Prettier + ESLint.
- SQL migrations: sequential numbering (`001_`, `002_`, …), never edit existing migrations.

### Branching Strategy

```
main          ← stable, deployable
develop       ← integration branch
feature/*     ← individual features
fix/*         ← bug fixes
release/*     ← release candidates
```

---

> Built with ❤️ using Go, PostgreSQL, etcd, Prometheus, and Grafana.
