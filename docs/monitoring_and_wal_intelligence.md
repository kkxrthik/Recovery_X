# RecoverX — Monitoring and WAL Intelligence Engine

> Architecture and Technical Reference for Prompt 3: Database Monitoring, WAL Intelligence, and Historical State Tracking.

---

## 1. Overview

RecoverX features an enterprise-grade monitoring and Write-Ahead Log (WAL) intelligence engine built natively in Go. The engine operates with bounded worker concurrency, context cancellation, non-blocking asynchronous persistence, and sub-millisecond cached reads.

```mermaid
flowchart TD
    subgraph Monitoring Engine
        Timer[Ticker 5s] --> Pool[Bounded Worker Pool]
        Pool --> W1[Worker 1: Primary Probe]
        Pool --> W2[Worker 2: Replica 1 Probe]
        Pool --> W3[Worker 3: Replica 2 Probe]
        Pool --> WAL[WAL Intelligence Analyzer]
        Pool --> BKP[Backup & Archive Verifier]
    end

    subgraph Cluster Under Observation
        W1 --> PG_Primary["Primary (PostgreSQL 15)"]
        W2 --> PG_Replica1["Standby 1 (Streaming Sync)"]
        W3 --> PG_Replica2["Standby 2 (Streaming Potential)"]
    end

    subgraph Storage & Analytics
        WAL --> RateCalc[Rolling WAL Rate & ETA]
        Pool --> Persist[(PostgreSQL History Tables)]
        Pool --> Cache[In-Memory RWMutex Cache]
        Cache --> API[REST Endpoints /api/* & /api/v1/*]
    end
```

---

## 2. Part A: Database Monitoring Metrics & Collection Methodology

Every metric collected by RecoverX originates directly from PostgreSQL system views, system functions, or infrastructure measurements.

| Metric | Source / SQL Query | Calculation Formula / Meaning |
|---|---|---|
| **Database Availability** | `SELECT pg_is_in_recovery();` | `true` if query returns cleanly; determines node role (`primary` vs `replica`). |
| **Connection Status** | Socket connection probe | `connected`, `degraded`, or `disconnected`. |
| **Connection Response Time** | High-resolution Go monotonic clock (`time.Since(start)`) | Round-trip latency in milliseconds for executing a lightweight system query. |
| **Active Connections** | `SELECT count(*) FROM pg_stat_activity WHERE state = 'active';` | Live active query backends executing user commands. |
| **Idle & Waiting Connections** | `SELECT count(*) FROM pg_stat_activity WHERE state LIKE 'idle in transaction%';` | Detects abandoned transactions and lock-waiting queries (`wait_event_type IS NOT NULL`). |
| **Connection Utilization %** | `(total_connections / max_connections) * 100` | Percentage of allocated connection slots in use (`SHOW max_connections`). |
| **CPU Utilization Estimate** | `(active_connections / max_connections) * 50%` | Approximates CPU saturation from active query backends. |
| **Memory Allocation** | `SHOW shared_buffers;` + active backends | `shared_buffers` bytes + `(active_connections * 4MB work_mem)`. |
| **Database Activity** | `pg_stat_database` | Cumulative `xact_commit`, `xact_rollback`, `tup_returned`, `tup_fetched`, `tup_inserted`, `tup_updated`, `tup_deleted`. |
| **Cache Hit Ratio %** | `(blks_hit / (blks_read + blks_hit)) * 100` | Measures buffer cache efficiency. Ratios > 99% indicate efficient memory utilization. |
| **Replication Status** | `pg_stat_replication` & `pg_stat_wal_receiver` | Connection state (`streaming`, `catchup`, `disconnected`), client IP, and application name. |
| **Replication Lag** | `pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn)` | Byte lag and duration lag (`EXTRACT(EPOCH FROM replay_lag)`). |
| **WAL Generation Rate** | Rolling samples of `pg_current_wal_lsn()` | `(LSN_t2 - LSN_t1) / (t2 - t1)` bytes per second. |
| **WAL Replay Progress** | `pg_last_wal_replay_lsn()` & `pg_last_xact_replay_timestamp()` | Replay position, replay velocity (B/s), and catchup ETA. |
| **Replica Sync State** | `pg_stat_replication.sync_state` | `sync` (synchronous commit), `async`, `potential` (candidate sync standby), `quorum`. |
| **Backup Status** | `recoverx.backups` / `pgbackrest info` | Latest backup ID, type (`full`/`diff`/`incr`), size, duration, start/stop LSN, age. |
| **WAL Archiving Status** | `pg_stat_archiver` | `archived_count`, `last_archived_wal`, `last_archived_time`, `failed_count`, `last_failed_wal`. |

---

## 3. Part B: WAL-Aware Intelligence & PostgreSQL Semantics

### A. LSN Formatting & Segment Mathematics

PostgreSQL Log Sequence Numbers (`LSN`) are 64-bit integers formatted as hexadecimal `X/Y`:
- `X`: 32-bit high word representing the logical 4GB cycle.
- `Y`: 32-bit low word representing the byte offset.

For standard 16 MB WAL segments:
$$\text{Segment Number} = \lfloor \text{LSN} / 16{,}777{,}216 \rfloor$$
$$\text{Segment Offset} = \text{LSN} \pmod{16{,}777{,}216}$$
$$\text{WAL File Name} = \text{TimelineID}_{8\text{ hex}} + \text{SegmentNumber}_{16\text{ hex}}$$

For example, LSN `0/12000610` on timeline `1` belongs to segment number $0\text{x}12 = 18$, generating WAL file `000000010000000000000012` with offset $0\text{x}610 = 1552$ bytes.

---

### B. Why Raw WAL Byte Lag Does NOT Equal User Data Loss

The RecoverX WAL intelligence engine does not equate raw byte lag directly to user record counts or table size for the following fundamental architectural reasons:

1. **Full Page Images (FPIs / Torn Page Protection)**:
   Under `full_page_writes = on`, PostgreSQL writes the complete 8,192-byte page image to WAL upon the first modification of that page following a checkpoint. A single 10-byte column update can generate an 8,240-byte WAL record.
2. **Record Framing & Header Overhead**:
   Every WAL record includes a 24-byte `XLogRecord` header, resource manager identification, transaction IDs, block references, and 8-byte `MAXALIGN` boundary padding.
3. **Uncommitted & Aborted Transactions**:
   Transactions that roll back generate WAL records during their execution. Standbys replay both the modifications and the eventual `XLOG_ABORT` record; this WAL volume represents zero net persisted user data.
4. **Maintenance & Non-Transaction WAL**:
   `VACUUM` cleanup, index block splits, sequence number block pre-allocations, and checkpoint synchronization markers generate WAL traffic independently of application transactions.
5. **Timeline Divergence**:
   Standbys promoted to primary branch onto a new timeline ID (`TLI = TLI + 1`). LSN differences across differing timelines cannot be subtracted directly without consulting `.history` files.

---

### C. Staleness & Interruption Detection Criteria

A replica is flagged as **Stale** (`is_stale = true`) if:
1. **Replay Byte Lag**: $\text{ReplayLagBytes} \ge 64\text{ MB}$ (configurable threshold), or
2. **Replay Time Lag**: $\text{ReplayLagDuration} \ge 30\text{s}$ while $\text{ReplayLagBytes} > 0$.

A replica is flagged as **Interrupted** (`interrupted = true`) if:
1. `streaming == false`, or
2. `pg_stat_wal_receiver` reports status other than `streaming`, or
3. Primary LSN is advancing while replica replay LSN has not advanced across three polling intervals ($> 15\text{s}$).

---

## 4. Part C: Monitoring History Schema

Persisted in PostgreSQL database `recoverx`:

1. **`node_health_history`**: Node availability, latencies, connection stats, CPU/memory estimates, cache hit ratios.
2. **`replication_history`**: Primary vs replica LSNs, sent/write/flush/replay positions, byte lag, time lag, staleness flags.
3. **`wal_positions_history`**: Timeline IDs, current/insert/receive/replay LSNs, WAL generation and replay rates.
4. **`monitoring_failures`**: Records failed probes, targets, error messages, and retry attempts.
5. **`cluster_state_changes`**: Tracks cluster promotions, failovers, node degradations, and recoveries.

---

## 5. Part D: REST API Endpoints

The API is exposed simultaneously under `/api/*` and `/api/v1/*`:

| Endpoint | Method | Description |
|---|---|---|
| `/api/clusters` | `GET` | Cluster high-level overview, node counts, primary endpoint, health state. |
| `/api/clusters/{id}/health` | `GET` | Health status (`healthy`, `degraded`, `critical`), node counts, lag summaries, active alerts. |
| `/api/nodes` | `GET` | Comprehensive metrics array across all cluster nodes. |
| `/api/nodes/{id}/health` | `GET` | Detailed health summary, connection utilization, latency, memory for a specific node. |
| `/api/nodes/{id}/replication` | `GET` | Replication metrics: sync state, streaming status, LSN positions, byte/duration lag, staleness. |
| `/api/nodes/{id}/wal` | `GET` | WAL metrics: current/replay LSN, WAL generation rate, archiving completeness, WAL semantics. |
| `/api/backups` | `GET` | Backup list from repository, latest backup metadata, archive completeness. |
| `/api/backups/{id}` | `GET` | Detailed metadata for a specific backup by ID. |

---

## 6. Engineering & Reliability Standards

- **Bounded Concurrency**: Uses Go buffered channel semaphores (`chan struct{}`) to cap concurrent probes.
- **Context Timeouts**: Every network probe has a strict 4-second deadline (`context.WithTimeout`).
- **Graceful Shutdown**: Context cancellation triggers `engine.Stop()` cleanly without leaking goroutines.
- **Exponential Backoff**: Retries failed connection probes with base backoff of 100ms doubling up to 3 retries.
- **Structured Logging**: Uses standard library `log/slog` with contextual attributes (`node_id`, `role`, `latency`, `error`).
- **Sub-Millisecond Read Latency**: In-memory `sync.RWMutex` cache serves API read endpoints instantly without issuing redundant database queries.
