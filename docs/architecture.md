# RecoverX — Architecture & Engine Reference

> This document provides a detailed description of every RecoverX component,
> how they interact, and the design principles that guide the platform.

---

## Table of Contents

- [System Overview](#system-overview)
- [Infrastructure Layer](#infrastructure-layer)
- [Engine Modules](#engine-modules)
  1. [Cluster Management](#1-cluster-management-internalcluster)
  2. [PostgreSQL Connection Pool](#2-postgresql-connection-pool-internalpostgres)
  3. [Replication Monitoring](#3-replication-monitoring-internalreplication)
  4. [Health Monitoring](#4-health-monitoring-internalhealth)
  5. [Failure Detection](#5-failure-detection-internaldetection)
  6. [Distributed Coordination](#6-distributed-coordination-internalcoordination)
  7. [Fencing](#7-fencing-internalfencing)
  8. [Failover Orchestration](#8-failover-orchestration-internalfailover)
  9. [Backup Management](#9-backup-management-internalbackup)
  10. [Point-in-Time Recovery](#10-point-in-time-recovery-internalpitr)
  11. [Recovery Orchestration](#11-recovery-orchestration-internalrecovery)
  12. [Consistency Verification](#12-consistency-verification-internalconsistency)
  13. [Reliability Benchmarking](#13-reliability-benchmarking-internalreliability)
  14. [Authentication & Authorization](#14-authentication--authorization-internalauth)
  15. [Audit Logging](#15-audit-logging-internalaudit)
  16. [Notifications](#16-notifications-internalnotifications)
- [Design Principles](#design-principles)
- [Data Flow](#data-flow)

---

## System Overview

RecoverX is a **control-plane service** that sits alongside a PostgreSQL cluster and provides:

- **Automatic failure detection** — consensus-based, tolerant of network partitions.
- **Automated failover** — promotes a healthy replica to primary with fencing to prevent split-brain.
- **Continuous replication monitoring** — tracks WAL lag, replication slots, and standby states.
- **Backup orchestration** — wraps pgBackRest for scheduled full/incremental backups.
- **Point-in-time recovery** — calculates target LSN/timestamp and orchestrates restore sequences.
- **Observability** — exposes a Prometheus `/metrics` endpoint; a pre-built Grafana dashboard ships out of the box.

The system is composed of **16 engine modules** that run as goroutines within a single Go binary.  
All distributed state is stored in a **3-node etcd cluster**, which provides linearisable key-value operations, distributed locks, and leader election.

---

## Infrastructure Layer

| Component            | Technology               | Role                                                      |
|----------------------|--------------------------|-----------------------------------------------------------|
| Primary Database     | PostgreSQL 15            | Sole write node; WAL streamed to replica                  |
| Streaming Replica    | PostgreSQL 15 hot-standby| Read replica; failover promotion candidate                |
| Distributed Store    | etcd v3.5 (3 nodes)      | Cluster state, distributed locks, leader election         |
| Backup Tool          | pgBackRest               | Full / differential / incremental backups + PITR          |
| Metrics              | Prometheus 2.x           | Time-series metric collection                             |
| Dashboards           | Grafana 10.x             | Visualisation and alerting                                |
| PG Metrics Exporter  | postgres-exporter 0.15   | Exposes PostgreSQL internals to Prometheus                |

---

## Engine Modules

### 1. Cluster Management (`internal/cluster`)

**Purpose:** Maintains the authoritative view of all PostgreSQL clusters managed by RecoverX.

**Key responsibilities:**
- Cluster registration and de-registration via REST API.
- Persisting cluster topology (primary/replica endpoints, roles, states) to etcd under the `/recoverx/clusters/` prefix.
- Watching for topology changes broadcast by other engines and reconciling the in-memory cluster registry.
- Providing a typed `ClusterClient` to other engines, so they never hard-code connection strings.

**Interactions:** Consumes from [Coordination](#6-distributed-coordination-internalcoordination); publishes topology updates consumed by [Health](#4-health-monitoring-internalhealth), [Replication](#3-replication-monitoring-internalreplication), and [Failover](#8-failover-orchestration-internalfailover).

---

### 2. PostgreSQL Connection Pool (`internal/postgres`)

**Purpose:** Abstracts all database connectivity behind a health-aware, role-routed connection pool.

**Key responsibilities:**
- Maintains separate `pgx` pools for primary (read-write) and replica (read-only) roles.
- Implements automatic reconnection with exponential back-off.
- Exposes `PrimaryPool()` and `ReplicaPool()` helpers so callers never manage raw connections.
- Collects per-pool metrics (active connections, wait time, errors) and exposes them on `/metrics`.

**Technology:** [`pgx/v5`](https://github.com/jackc/pgx) connection pool.

---

### 3. Replication Monitoring (`internal/replication`)

**Purpose:** Tracks the health and lag of every streaming replica in real time.

**Key responsibilities:**
- Polls `pg_stat_replication` on the primary at a configurable interval.
- Calculates WAL lag in bytes and seconds for each standby.
- Detects stalled or disconnected replicas and raises events on the internal event bus.
- Publishes `replication_lag_bytes` and `replication_lag_seconds` Prometheus gauges.
- Monitors replication slot bloat — alerts if a slot's `restart_lsn` falls dangerously far behind.

---

### 4. Health Monitoring (`internal/health`)

**Purpose:** Provides a continuous liveness and readiness signal for every node in the cluster.

**Key responsibilities:**
- Writes a heartbeat row to `recoverx.heartbeat` on the primary at a configurable interval to verify the write path.
- Executes `pg_isready` probes against all nodes.
- Checks etcd endpoint health via `etcdctl endpoint health`.
- Aggregates results into a structured `ClusterHealth` object exposed via `/api/v1/clusters/:id/status`.
- Publishes `up{service=...}` Prometheus gauges consumed by the Grafana dashboard.

---

### 5. Failure Detection (`internal/detection`)

**Purpose:** Determines — with high confidence and low false-positive rate — whether the primary has failed.

**Key responsibilities:**
- Implements a **quorum-based detection** algorithm: at least `⌊N/2⌋ + 1` monitors must independently agree a node is unreachable before a failure is declared.
- Maintains a sliding window of health samples; a failure is confirmed only after `threshold` consecutive negative samples.
- Uses etcd distributed counters to avoid split-brain detection (two halves of the network each thinking the other has failed).
- Exposes a `FailureEvent` channel consumed by [Failover Orchestration](#8-failover-orchestration-internalfailover).

---

### 6. Distributed Coordination (`internal/coordination`)

**Purpose:** All distributed locking and leader election backed by etcd.

**Key responsibilities:**
- Implements a `LeaderElector` using `etcd/client/v3/concurrency.Session` and `Election`.  Only the elected leader runs the [Failover](#8-failover-orchestration-internalfailover) and [Detection](#5-failure-detection-internaldetection) engines to avoid duplicate actions.
- Provides `AcquireLock(key, ttl)` / `ReleaseLock(key)` primitives for critical sections (e.g., promoting a replica).
- Watches `/recoverx/leader` and re-elects within seconds of leader loss.
- Stores all cluster state mutations under etcd with optimistic concurrency (CAS operations).

---

### 7. Fencing (`internal/fencing`)

**Purpose:** Prevents a formerly primary node from accepting writes after a failover — the split-brain killer.

**Key responsibilities:**
- Issues **fencing tokens** (monotonically increasing epoch numbers stored in etcd) before every failover.
- After failover, the old primary rejects any write that arrives with a stale (lower) epoch token.
- Supports **STONITH** (Shoot The Other Node In The Head) via configurable scripts — e.g., revoking cloud firewall rules, calling VM stop APIs, or revoking the PG replication slot on the old primary.
- Integrates with [Failover Orchestration](#8-failover-orchestration-internalfailover) as a mandatory pre-flight step.

> [!CAUTION]
> Fencing must be configured and tested before enabling automated failover in production. Misconfigured fencing can cause data loss.

---

### 8. Failover Orchestration (`internal/failover`)

**Purpose:** Executes the full failover sequence safely and atomically.

**Key responsibilities:**
1. **Pre-flight checks** — verifies quorum, acquires the distributed failover lock, selects the most up-to-date replica (by `replay_lsn`).
2. **Fencing** — calls the [Fencing](#7-fencing-internalfencing) engine to isolate the old primary.
3. **Promotion** — issues `pg_promote()` on the selected replica.
4. **Topology update** — writes the new primary endpoint to etcd; notifies [Cluster Management](#1-cluster-management-internalcluster).
5. **Validation** — waits for the new primary to accept connections; runs a write-path smoke test.
6. **Notifications** — emits a `failover.completed` event to [Notifications](#16-notifications-internalnotifications).
7. **Rollback** — if any step fails, attempts to restore the original topology and raises a `failover.failed` alert.

**Expected RTO:** < 30 seconds in a typical Docker deployment; < 10 seconds in a low-latency bare-metal setup.

---

### 9. Backup Management (`internal/backup`)

**Purpose:** Wraps pgBackRest to provide a managed backup lifecycle.

**Key responsibilities:**
- Schedules full, differential, and incremental backups via configurable cron expressions (stored in etcd).
- Invokes `pgbackrest backup --type=full|diff|incr --stanza=recoverx`.
- Tracks backup metadata (start/end time, size, WAL range, status) in the `recoverx.backups` table.
- Applies retention policy by calling `pgbackrest expire`.
- Exposes `GET /api/v1/backups` and `POST /api/v1/backups` REST endpoints.

---

### 10. Point-in-Time Recovery (`internal/pitr`)

**Purpose:** Calculates and validates PITR targets before handing off to [Recovery Orchestration](#11-recovery-orchestration-internalrecovery).

**Key responsibilities:**
- Accepts a target timestamp or LSN from the REST API.
- Queries the backup catalogue to find the most recent full backup that precedes the target.
- Calculates the WAL segments required to reach the target from that backup.
- Validates that the required WAL segments exist in the pgBackRest repository.
- Returns a typed `PITRPlan` consumed by [Recovery Orchestration](#11-recovery-orchestration-internalrecovery).

---

### 11. Recovery Orchestration (`internal/recovery`)

**Purpose:** Coordinates the multi-step sequence required to restore a cluster from backup.

**Key responsibilities:**
1. Isolates the target node (pauses connections, fences the node).
2. Calls `pgbackrest restore --stanza=recoverx --target=<lsn|time>`.
3. Writes `recovery_target_action = 'promote'` to `postgresql.auto.conf`.
4. Starts PostgreSQL and monitors recovery progress via `pg_stat_recovery`.
5. Validates data integrity using [Consistency Verification](#12-consistency-verification-internalconsistency).
6. Re-registers the restored node with [Cluster Management](#1-cluster-management-internalcluster).

---

### 12. Consistency Verification (`internal/consistency`)

**Purpose:** Verifies data integrity after failover or recovery operations.

**Key responsibilities:**
- Runs `pgbackrest verify --stanza=recoverx` to check backup repository integrity.
- Executes application-layer checksum queries against sentinel tables to confirm data was not corrupted.
- Compares row counts and sequence maximums between primary and replica after a failover.
- Reports results as `consistency.ok` or `consistency.failed` events on the event bus.

---

### 13. Reliability Benchmarking (`internal/reliability`)

**Purpose:** Continuously verifies that the cluster meets its SLA targets under realistic load.

**Key responsibilities:**
- Injects a configurable synthetic write workload (TPC-B style) against the primary.
- Measures p50/p95/p99 write latency and throughput.
- Verifies replica read latency and replication lag under load.
- Publishes results as Prometheus histograms (`recoverx_write_latency_seconds`, `recoverx_replica_lag_under_load_seconds`).
- Can be used to validate that failover RTO remains within SLA bounds.

---

### 14. Authentication & Authorization (`internal/auth`)

**Purpose:** Secures all RecoverX API endpoints.

**Key responsibilities:**
- Issues signed JWT tokens on successful login (`POST /api/v1/auth/login`).
- Validates tokens on every protected endpoint via a `gin` middleware.
- Implements RBAC with three built-in roles: `viewer`, `operator`, `admin`.
  - `viewer` — read-only access to cluster status and backups.
  - `operator` — can trigger manual failover and backup operations.
  - `admin` — full access including cluster registration and user management.
- Token refresh flow with configurable expiry (`JWT_SECRET`, `JWT_EXPIRY_HOURS`).

---

### 15. Audit Logging (`internal/audit`)

**Purpose:** Provides a tamper-evident record of every state-changing operation.

**Key responsibilities:**
- Intercepts all mutating API requests via middleware and writes structured audit records to `recoverx.audit_log`.
- Each record captures: timestamp, actor (user ID + IP), operation, target resource, before/after state (JSON), and outcome.
- Exposes `GET /api/v1/audit` with filtering by time range, actor, and operation type.
- Optionally streams audit events to an external SIEM via webhook (configurable).

---

### 16. Notifications (`internal/notifications`)

**Purpose:** Delivers real-time alerts on cluster events to operators via multiple channels.

**Key responsibilities:**
- Subscribes to the internal event bus for `failover.*`, `backup.*`, `replication.lag.*`, and `detection.*` events.
- Dispatches notifications via configurable channels:
  - **Webhook** — POST a JSON payload to any HTTP endpoint.
  - **Slack** — Uses incoming webhooks API.
  - **Email** — SMTP with configurable templates.
- Rate-limits notifications to avoid alert storms (configurable per-channel cool-down period).
- Stores notification history in `recoverx.notifications` for audit purposes.

---

## Design Principles

### 1. Safety Over Availability
RecoverX prioritises preventing data loss (consistency) over maximising uptime. Automated failover will not proceed if fencing cannot be confirmed.

### 2. Consensus-Based Decision Making
No single process decides to trigger a failover. At least a quorum of health monitors must agree that a node has failed before action is taken.

### 3. All State in etcd
No local disk state drives control-plane decisions. Every piece of cluster topology, lock, and epoch number lives in etcd — making the RecoverX backend itself stateless and horizontally scalable.

### 4. Observability First
Every engine exposes Prometheus metrics. The Grafana dashboard ships pre-built. Structured JSON logging goes to stdout for log aggregators.

### 5. Progressive Automation
Automated failover can be disabled per-cluster, allowing operators to validate the detection pipeline before enabling automatic promotion. Manual failover is always available via the API.

### 6. Idempotent Operations
Recovery and failover operations are idempotent. Rerunning a failed operation always produces the same final state without additional side effects.

---

## Data Flow

```
                         ┌─────────────────────────┐
                         │      Frontend (SPA)      │
                         └────────────┬────────────┘
                                      │ HTTP / WebSocket
                         ┌────────────▼────────────┐
                         │   RecoverX Backend API   │
                         │  (auth, audit, REST)     │
                         └──┬──────────────────┬───┘
                            │                  │
              ┌─────────────▼──┐    ┌──────────▼──────────┐
              │  Cluster Mgmt  │    │  Coord / etcd client │
              │  + Health Mon  │    │  (leader election,   │
              └────────┬───────┘    │   distributed locks) │
                       │            └──────────┬───────────┘
              ┌────────▼───────┐              │
              │   Replication  │    ┌──────────▼───────────┐
              │   Monitoring   │    │   3-node etcd cluster │
              └────────┬───────┘    └──────────────────────┘
                       │
              ┌────────▼───────┐    ┌────────────────────────┐
              │Failure Detection│───►│  Failover Orchestrator │
              └────────────────┘    │  (fence → promote →    │
                                    │   validate → notify)   │
                                    └────────────────────────┘
                                               │
                              ┌────────────────▼────────────────┐
                              │  PostgreSQL Primary → Replica   │
                              │  (streaming WAL replication)    │
                              └────────────────────────────────-┘
                                               │
                              ┌────────────────▼────────────────┐
                              │  pgBackRest (backup / PITR)     │
                              └─────────────────────────────────┘
```

**Event flow summary:**

1. **Health** engine polls all nodes every 5 s and publishes `NodeHealthEvent` to the event bus.
2. **Detection** engine accumulates events; after `threshold` failures, emits `FailureDetectedEvent`.
3. **Coordination** ensures only the elected leader acts on `FailureDetectedEvent`.
4. **Failover** engine executes: Fencing → Promotion → Topology Update → Validation → Notification.
5. **Notifications** engine dispatches alerts to Slack/webhook/email.
6. **Audit** engine writes a full record of steps 3-5 to `recoverx.audit_log`.
7. **Replication** engine begins tracking the new replica relationship immediately after topology update.
