# RecoverX — PostgreSQL Cluster, Streaming Replication & Backup Infrastructure

This document details the architecture, configuration rationales, consistency and availability trade-offs, verification procedures, and backup/recovery infrastructure implemented for RecoverX in Prompt 2.

---

## 1. Cluster Architecture Overview

RecoverX orchestrates a production-grade PostgreSQL 15 cluster featuring:
- **1 Primary Node (`postgres-primary`)**: Read-write master node that generates write-ahead logs (WAL) and manages streaming replication senders and WAL archiving.
- **2 Streaming Replica Nodes (`postgres-replica1`, `postgres-replica2`)**: Read-only hot-standby nodes continuously streaming WAL over TCP via dedicated replication slots.
- **Dedicated Persistent Volumes**: 
  - `postgres-primary-data`: Stores primary database cluster files (`PGDATA`).
  - `postgres-replica1-data`: Stores replica 1 database cluster files.
  - `postgres-replica2-data`: Stores replica 2 database cluster files.
  - `pgbackrest-repo`: Persistent backup and WAL archive repository volume decoupled from container lifecycles.
- **Dedicated Backup Service (`pgbackrest`)**: Manages scheduled full, differential, and incremental backups, integrity checks, and restore validation.

```mermaid
flowchart TD
    subgraph Client Application Layer
        App[RecoverX Backend Engine]
    end

    subgraph PostgreSQL High-Availability Cluster
        Primary["PostgreSQL 15 Primary\n(Port 5432, Read-Write)\nWAL Level: replica"]
        Replica1["PostgreSQL 15 Standby 1\n(Port 5433, Read-Only)\nSlot: replica1_slot"]
        Replica2["PostgreSQL 15 Standby 2\n(Port 5434, Read-Only)\nSlot: replica2_slot"]
    end

    subgraph Backup & Archive Storage
        Repo[("Persistent pgBackRest Volume\n(/var/lib/pgbackrest)\nFull / Diff / Incr Backups\nContinuous WAL Segments")]
    end

    App -->|Read-Write Queries| Primary
    App -->|Read-Only Queries| Replica1
    App -->|Read-Only Queries| Replica2

    Primary -->|Streaming Replication\n(Quorum Sync: FIRST 1)| Replica1
    Primary -->|Streaming Replication\n(Quorum Sync: FIRST 1)| Replica2

    Primary -->|archive_command:\npgbackrest archive-push| Repo
    Replica1 -.->|restore_command:\nfallback archive-get| Repo
    Replica2 -.->|restore_command:\nfallback archive-get| Repo
```

---

## 2. PostgreSQL Configuration Rationales

### A. WAL Generation & Checkpoint Tuning
| Parameter | Setting | Rationale |
|---|---|---|
| `wal_level` | `replica` | Emits all necessary WAL records to support physical streaming replication, hot standby queries, continuous archiving, and Point-in-Time Recovery. |
| `wal_log_hints` | `on` | Required for `pg_rewind` to safely rewind an old primary after failover by writing full page images when hint bits change. |
| `wal_buffers` | `16MB` | Prevents WAL buffer contention under concurrent transaction bursts without excessive memory usage. |
| `checkpoint_completion_target` | `0.9` | Spreads checkpoint writes across 90% of the checkpoint interval (`checkpoint_timeout = 5min`), eliminating disk I/O latency spikes. |
| `max_wal_size` / `min_wal_size` | `1GB` / `80MB` | Bounds disk consumption during high write volume while maintaining adequate checkpoint intervals. |

### B. WAL Retention & Replication Slot Controls
| Parameter | Setting | Rationale |
|---|---|---|
| `wal_keep_size` | `512MB` | Keeps at least 512 MB of recent WAL segments in `pg_wal` even if replicas temporarily disconnect. |
| `max_slot_wal_keep_size` | `4GB` | Hard safety ceiling. Prevents an offline or stuck replica slot from holding WAL indefinitely and exhausting primary disk space. |
| `max_wal_senders` | `10` | Allows concurrent streaming to replica1, replica2, pg_basebackup instances, and administrative monitors. |
| `max_replication_slots` | `10` | Allocates slots for each standby (`replica1_slot`, `replica2_slot`) and operational backup slots. |

### C. Standby & Read Replicas
| Parameter | Setting | Rationale |
|---|---|---|
| `hot_standby` | `on` | Permits read-only SQL queries on standbys during WAL replay. |
| `hot_standby_feedback` | `on` | Notifies the primary of the oldest active transaction running on the standby, preventing primary autovacuum from removing dead rows still needed by standby queries. |
| `max_standby_streaming_delay` | `30s` | Maximum grace period for standby queries before cancelling conflicting queries when replaying primary WAL. |
| `wal_receiver_status_interval` | `2s` | Standby sends heartbeat and LSN replay feedback to the primary every 2 seconds for precise lag tracking. |
| `restore_command` | `pgbackrest --stanza=recoverx archive-get %f "%p"` | Critical resilience safeguard: if streaming replication drops packets or falls behind `wal_keep_size`, the standby automatically retrieves missing WAL segments from the pgBackRest archive repository. |

---

## 3. Consistency vs. Availability Trade-Offs

The RecoverX cluster is configured with **Quorum Synchronous Streaming Replication**:

```sql
synchronous_commit = on
synchronous_standby_names = 'FIRST 1 (replica1, replica2)'
```

### Analysis of Trade-Offs

```
                      Consistency (RPO = 0)
                              ▲
                             / \
                            /   \
  Quorum Sync Replication  /  ★  \
  (FIRST 1 of 2 Replicas) /       \
                         /_________\
Availability (Survives 1 failure)   Write Latency (1 network RTT)
```

1. **Zero Data Loss (RPO = 0)**:
   - When a client issues `COMMIT`, PostgreSQL waits until the WAL flush has completed locally on the primary AND has been confirmed flushed to disk on at least **one** standby (`replica1` or `replica2`).
   - If the primary crashes immediately after acknowledging a commit, the committed transaction is guaranteed to exist on the standby promoted to primary.

2. **High Availability Under Node Failure**:
   - In a 1-primary, 1-replica setup with synchronous replication, if the single replica restarts or fails, **all write transactions on the primary block indefinitely**, causing complete write outage.
   - By deploying **two** replicas (`replica1` and `replica2`) with `FIRST 1 (replica1, replica2)`:
     - If `replica1` goes down for patching, maintenance, or reboot, transactions continue committing against `replica2` with **zero downtime**.
     - Only if **both** replicas are simultaneously down will primary writes pause to protect consistency.

3. **Comparison of `synchronous_commit` Levels**:
   - `off`: Maximum throughput, but up to 3× `wal_writer_delay` data loss on crash.
   - `local`: Durability on primary disk only; asynchronous replication to standbys. Non-zero RPO on primary loss.
   - `remote_write`: Standby received WAL and wrote to OS buffer cache (survives Postgres process crash, vulnerable to host power failure).
   - `on` (RecoverX Choice): WAL is guaranteed written to persistent disk on primary and synchronous standby. RPO = 0.
   - `remote_apply`: Waits until the standby has *replayed* the transaction, guaranteeing zero lag on replica reads, but introduces transaction replay latency into the write path.

---

## 4. Replication Verification Runbook

RecoverX includes a complete suite of verification scripts in `scripts/replication/`:

### 1. Data Insertion on Primary
```bash
bash scripts/replication/insert_test_data.sh localhost 5432 recoverx recoverx 20
```
- Writes sequenced records containing UUIDs, transaction timestamps, and batch identifiers into `recoverx.replication_test`.
- Records `pg_current_wal_lsn()` before and after insertion.

### 2. Verify Data Propagation to Both Replicas
```bash
bash scripts/replication/verify_replication.sh
```
- Connects to Primary (5432), Replica 1 (5433), and Replica 2 (5434).
- Checks `pg_is_in_recovery()`: Primary = `false`, Replica 1 = `true`, Replica 2 = `true`.
- Verifies exact record counts and validates hash matching of the latest replicated records.

### 3. Inspect Primary Replication Sender (`pg_stat_replication`)
```bash
bash scripts/replication/inspect_stat_replication.sh
```
- Displays connected replicas, client IP addresses, state (`streaming`), sync states (`sync` vs `potential`), `sent_lsn`, `write_lsn`, `flush_lsn`, and `replay_lsn`.

### 4. Inspect Standby Receiver (`pg_stat_wal_receiver`)
```bash
bash scripts/replication/inspect_wal_receiver.sh localhost 5433
```
- Displays receiver status, `receive_start_lsn`, received timeline ID (`received_tli`), slot name (`replica1_slot`), and primary host connection info.

### 5. Compare WAL LSN Positions & Measure Byte Lag
```bash
bash scripts/replication/compare_wal_lsn.sh
bash scripts/replication/measure_lag.sh
```
- Computes exact byte lag via `pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn)`.
- Calculates time lag in seconds: `EXTRACT(EPOCH FROM (now() - pg_last_xact_replay_timestamp()))`.

### 6. Test Replica Downtime, Catchup, and Resumption
```bash
bash scripts/replication/test_replica_restart.sh recoverx-postgres-replica2 5434
```
- Stops `recoverx-postgres-replica2`.
- Generates 25 new transactions on primary while replica2 is offline.
- Restarts replica2.
- Monitors WAL receiver reconnection and polls until byte lag reaches 0.
- Confirms all 25 outage transactions replicated successfully.

### 7. Identify Desynchronization & Re-cloning
```bash
bash scripts/replication/check_resync_needed.sh localhost 5433 replica1_slot
```
- Checks for:
  - `pg_replication_slots.wal_status == 'lost'`.
  - Missing replication slot on primary.
  - Timeline divergence (`received_tli != primary_tli`).
- If desynchronization is detected, automated re-cloning is executed via:
```bash
bash scripts/replication/reclone_replica.sh recoverx-postgres-replica1 replica1 replica1_slot
```

---

## 5. Backup Infrastructure with pgBackRest

pgBackRest is integrated directly into the cluster with its repository located on persistent volume `pgbackrest-repo` mounted to `/var/lib/pgbackrest`.

### Backup Policies & Schedule
- **Full Backup**: Weekly (Sundays at 02:00 UTC) via `scripts/backup/backup_full.sh`.
- **Differential Backup**: Daily (Mon-Sat at 02:00 UTC) via `scripts/backup/backup_diff.sh`. Only backs up pages altered since the last Full backup.
- **Incremental Backup**: Hourly (03:00 - 23:00 UTC) via `scripts/backup/backup_incr.sh`. Only backs up pages altered since the previous backup.
- **Continuous Archiving**: Every filled WAL segment (16MB) or every 60 seconds (`archive_timeout = 60s`) is immediately pushed to the repository via `archive-push`.

### Retention Strategy
```ini
repo1-retention-full=7          # Keep 7 full backups
repo1-retention-diff=14         # Keep 14 differential backups
repo1-retention-archive-type=full
repo1-retention-archive=7       # Retain WAL archive associated with all 7 full backups
```

### Integrity Verification & Testing
- **Integrity Validation**:
  ```bash
  bash scripts/backup/verify_backup.sh
  ```
  Runs `pgbackrest --stanza=recoverx check`, validates repository manifests, and inspects archived WAL ranges.
- **Continuous WAL Archive Monitoring**:
  ```bash
  bash scripts/backup/monitor_wal_archive.sh
  ```
  Queries `pg_stat_archiver` (`archived_count`, `failed_count`, `last_failed_time`).
- **Non-Destructive Restore Testing**:
  ```bash
  bash scripts/backup/test_restore.sh
  ```
  Spins up an isolated container, restores a base backup and WAL replays into `/tmp/pg_restore_test`, boots PostgreSQL on port 5499, validates database availability and table row counts, and shuts down cleanly without affecting the live cluster.

---

## 6. Point-in-Time Recovery (PITR) Preparation

Continuous WAL archiving allows restoring the database to any microsecond in history or to named transaction boundaries:

### 1. Creating Named Restore Points
```bash
bash scripts/pitr/create_restore_point.sh "pre_schema_migration_v2"
```
- Executes `SELECT pg_create_restore_point('pre_schema_migration_v2');`.
- Triggers `SELECT pg_switch_wal();` to immediately push the WAL segment containing the restore point into the pgBackRest archive.

### 2. Preparing Recovery Parameters
```bash
bash scripts/pitr/prepare_pitr.sh /var/lib/postgresql/data_pitr name "pre_schema_migration_v2" promote
```
- Configures `restore_command = 'pgbackrest --stanza=recoverx archive-get %f "%p"'`.
- Configures `recovery_target_name` (or `recovery_target_time`, `recovery_target_xid`, `recovery_target_lsn`).
- Sets `recovery_target_action = 'promote'`.
- Writes `recovery.signal`.

### 3. Executing PITR & Verifying Restored Database
```bash
bash scripts/pitr/perform_pitr.sh recoverx-postgres-primary /var/lib/postgresql/data_pitr name "pre_schema_migration_v2"
bash scripts/pitr/verify_recovered_db.sh recoverx-postgres-primary /var/lib/postgresql/data_pitr 5499
```
- Replays WAL up to the exact transaction boundary.
- Promotes database to read-write (`pg_is_in_recovery() = false`).
- Verifies write path liveness.

---

## 7. Backup Limitations & Production Safeguards

1. **Network & I/O Saturation During Full Backups**:
   - Full backups read all database pages. To prevent I/O throttling of production traffic, `process-max=2` and compression `compress-type=lz4` are configured.
2. **Replication Slot WAL Accumulation**:
   - If a standby node is disconnected permanently, its replication slot will retain WAL on the primary. The safeguard `max_slot_wal_keep_size = 4GB` drops slot retention before disk space is exhausted.
3. **WAL Archive Lag**:
   - Under extremely high transaction write rates, WAL segments may accumulate faster than `archive-push` can transfer them. The `monitor_wal_archive.sh` script and Go `/api/v1/backup/archive-status` endpoint raise alerts if `failed_count > 0`.
4. **Credential Security**:
   - All replication and backup passwords (`POSTGRES_REPLICATION_PASSWORD`, `POSTGRES_PASSWORD`, `JWT_SECRET`) are injected dynamically via environment variables (`.env`) and Docker secrets, with zero plaintext credentials committed to source code.
