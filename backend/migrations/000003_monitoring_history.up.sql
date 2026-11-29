-- 000003_monitoring_history.up.sql
-- RecoverX Part C: Monitoring History and State Tracking

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Node Health History
CREATE TABLE IF NOT EXISTS node_health_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    node_id VARCHAR(100) NOT NULL,
    role VARCHAR(50) NOT NULL,
    is_healthy BOOLEAN NOT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'unknown',
    latency_ms DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    active_connections INT NOT NULL DEFAULT 0,
    idle_connections INT NOT NULL DEFAULT 0,
    max_connections INT NOT NULL DEFAULT 0,
    connection_utilization_pct DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    cpu_utilization_pct DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    memory_used_bytes BIGINT NOT NULL DEFAULT 0,
    tps DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    cache_hit_ratio DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    message TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_node_health_node_id_checked ON node_health_history (node_id, checked_at DESC);
CREATE INDEX IF NOT EXISTS idx_node_health_checked ON node_health_history (checked_at DESC);

-- 2. Replication History
CREATE TABLE IF NOT EXISTS replication_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    primary_node_id VARCHAR(100) NOT NULL,
    replica_node_id VARCHAR(100) NOT NULL,
    application_name VARCHAR(100) NOT NULL DEFAULT '',
    sync_state VARCHAR(50) NOT NULL DEFAULT 'async',
    streaming BOOLEAN NOT NULL DEFAULT false,
    primary_lsn VARCHAR(64) NOT NULL DEFAULT '',
    sent_lsn VARCHAR(64) NOT NULL DEFAULT '',
    write_lsn VARCHAR(64) NOT NULL DEFAULT '',
    flush_lsn VARCHAR(64) NOT NULL DEFAULT '',
    replay_lsn VARCHAR(64) NOT NULL DEFAULT '',
    lag_bytes BIGINT NOT NULL DEFAULT 0,
    lag_duration_ms BIGINT NOT NULL DEFAULT 0,
    is_stale BOOLEAN NOT NULL DEFAULT false,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_repl_history_nodes ON replication_history (replica_node_id, checked_at DESC);
CREATE INDEX IF NOT EXISTS idx_repl_history_checked ON replication_history (checked_at DESC);

-- 3. WAL Positions History
CREATE TABLE IF NOT EXISTS wal_positions_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    node_id VARCHAR(100) NOT NULL,
    timeline_id INT NOT NULL DEFAULT 1,
    current_lsn VARCHAR(64) NOT NULL DEFAULT '',
    insert_lsn VARCHAR(64) NOT NULL DEFAULT '',
    receive_lsn VARCHAR(64) NOT NULL DEFAULT '',
    replay_lsn VARCHAR(64) NOT NULL DEFAULT '',
    wal_generation_rate_bytes_sec DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    replay_rate_bytes_sec DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    last_archived_wal VARCHAR(64) NOT NULL DEFAULT '',
    archived_count BIGINT NOT NULL DEFAULT 0,
    failed_count BIGINT NOT NULL DEFAULT 0,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_wal_positions_node ON wal_positions_history (node_id, checked_at DESC);
CREATE INDEX IF NOT EXISTS idx_wal_positions_checked ON wal_positions_history (checked_at DESC);

-- 4. Monitoring Failures Tracking
CREATE TABLE IF NOT EXISTS monitoring_failures (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    target_type VARCHAR(50) NOT NULL, -- 'node', 'replication', 'wal', 'backup'
    target_id VARCHAR(100) NOT NULL,
    error_message TEXT NOT NULL,
    retry_count INT NOT NULL DEFAULT 0,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_mon_failures_occurred ON monitoring_failures (occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_mon_failures_target ON monitoring_failures (target_type, target_id);

-- 5. Cluster State Changes
CREATE TABLE IF NOT EXISTS cluster_state_changes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id VARCHAR(100) NOT NULL DEFAULT 'default',
    node_id VARCHAR(100) NOT NULL,
    previous_state VARCHAR(50) NOT NULL,
    new_state VARCHAR(50) NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    changed_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_state_changes_cluster ON cluster_state_changes (cluster_id, changed_at DESC);
CREATE INDEX IF NOT EXISTS idx_state_changes_node ON cluster_state_changes (node_id, changed_at DESC);
