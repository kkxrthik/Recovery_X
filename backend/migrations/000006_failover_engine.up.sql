-- Migration 000006: Failover Engine
-- Implements the persistent state machine, replica selection records, and data-loss reporting.

SET search_path TO recoverx, public;

-- Replace the Prompt 1 stub failover_events table with the full Prompt 6 state machine table.
DROP TABLE IF EXISTS failover_events CASCADE;

-- ── Failover Events (the top-level record for every failover operation) ──────
CREATE TABLE IF NOT EXISTS failover_events (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id              TEXT        NOT NULL DEFAULT 'recoverx-default',
    state                   TEXT        NOT NULL DEFAULT 'INITIATED',
    -- Who failed / who was selected
    old_primary_id          TEXT        NOT NULL,
    new_primary_id          TEXT,
    -- Trigger info
    trigger_type            TEXT        NOT NULL DEFAULT 'automatic', -- automatic | manual
    trigger_reason          TEXT,
    failure_classification  TEXT,
    initiated_by            TEXT        NOT NULL DEFAULT 'controller',
    -- State timestamps
    initiated_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    failure_confirmed_at    TIMESTAMPTZ,
    fencing_started_at      TIMESTAMPTZ,
    fencing_verified_at     TIMESTAMPTZ,
    replica_selected_at     TIMESTAMPTZ,
    promotion_started_at    TIMESTAMPTZ,
    promotion_verified_at   TIMESTAMPTZ,
    completed_at            TIMESTAMPTZ,
    -- WAL / data-loss evidence
    old_primary_lsn         TEXT,
    selected_replica_lsn    TEXT,
    replication_lag_bytes   BIGINT,
    replication_lag_ms      BIGINT,
    potential_data_loss     TEXT        NOT NULL DEFAULT 'unknown',  -- zero | minimal | potential | unknown
    observed_recovery_lsn   TEXT,
    -- Duration (ms)
    total_duration_ms       BIGINT,
    -- Error info
    error_message           TEXT,
    -- Idempotency guard: only one non-terminal operation per cluster
    CONSTRAINT failover_state_check CHECK (state IN (
        'INITIATED','FAILURE_CONFIRMED','FENCING_IN_PROGRESS','FENCING_VERIFIED',
        'REPLICA_SELECTED','PROMOTION_IN_PROGRESS','PROMOTION_VERIFIED',
        'COMPLETED','FAILED','MANUAL_INTERVENTION_REQUIRED'
    ))
);

CREATE INDEX IF NOT EXISTS idx_failover_events_cluster_id  ON failover_events(cluster_id);
CREATE INDEX IF NOT EXISTS idx_failover_events_state        ON failover_events(state);
CREATE INDEX IF NOT EXISTS idx_failover_events_initiated_at ON failover_events(initiated_at DESC);

-- ── Failover State Transitions (every step persisted) ────────────────────────
CREATE TABLE IF NOT EXISTS failover_transitions (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    failover_id       UUID        NOT NULL REFERENCES failover_events(id) ON DELETE CASCADE,
    from_state        TEXT        NOT NULL,
    to_state          TEXT        NOT NULL,
    message           TEXT,
    details           JSONB,
    transitioned_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_failover_transitions_failover_id ON failover_transitions(failover_id);

-- ── Replica Candidates (ranked list evaluated per failover) ───────────────────
CREATE TABLE IF NOT EXISTS failover_replica_candidates (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    failover_id       UUID        NOT NULL REFERENCES failover_events(id) ON DELETE CASCADE,
    node_id           TEXT        NOT NULL,
    sync_state        TEXT,       -- sync | potential | async
    is_streaming      BOOLEAN     NOT NULL DEFAULT FALSE,
    replay_lsn        TEXT,
    lag_bytes         BIGINT,
    lag_duration_ms   BIGINT,
    eligibility_score FLOAT8      NOT NULL DEFAULT 0,
    is_eligible       BOOLEAN     NOT NULL DEFAULT FALSE,
    is_selected       BOOLEAN     NOT NULL DEFAULT FALSE,
    data_loss_risk    TEXT,
    assessment_reason TEXT,
    evaluated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_failover_candidates_failover_id ON failover_replica_candidates(failover_id);

-- ── Cluster Primary Metadata (tracks current authoritative primary) ───────────
CREATE TABLE IF NOT EXISTS cluster_primary (
    cluster_id          TEXT        PRIMARY KEY,
    primary_node_id     TEXT        NOT NULL,
    primary_host        TEXT        NOT NULL,
    primary_port        INT         NOT NULL DEFAULT 5432,
    promoted_at         TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    failover_id         UUID        REFERENCES failover_events(id),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Insert default cluster primary record
INSERT INTO cluster_primary (cluster_id, primary_node_id, primary_host, primary_port)
VALUES ('recoverx-default', 'primary-1', 'postgres-primary', 5432)
ON CONFLICT (cluster_id) DO NOTHING;
