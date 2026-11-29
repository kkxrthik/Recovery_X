-- Migration 000007: Recovery Orchestration, Consistency Verification, PITR & RTO/RPO

SET search_path TO recoverx, public;

CREATE TABLE IF NOT EXISTS recovery_operations (
    id                              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id                      TEXT        NOT NULL DEFAULT 'recoverx-default',
    recovery_type                   TEXT        NOT NULL CHECK (recovery_type IN (
        'old_primary_rejoin', 'replica_rebuild', 'backup_restore', 'pitr'
    )),
    target_node_id                  TEXT        NOT NULL,
    source_primary_id               TEXT,
    state                           TEXT        NOT NULL DEFAULT 'RECOVERY_REQUESTED' CHECK (state IN (
        'RECOVERY_REQUESTED', 'VALIDATING', 'BACKUP_CHECK',
        'RESTORE_IN_PROGRESS', 'WAL_REPLAY_IN_PROGRESS',
        'DATABASE_STARTING', 'REPLICATION_CONFIGURING',
        'CONSISTENCY_CHECK', 'COMPLETED', 'FAILED', 'MANUAL_INTERVENTION_REQUIRED'
    )),
    checkpoint                      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    retry_count                     INT         NOT NULL DEFAULT 0,
    max_retries                     INT         NOT NULL DEFAULT 3,
    requested_by                    TEXT        NOT NULL DEFAULT 'operator',
    approval_confirmed              BOOLEAN     NOT NULL DEFAULT FALSE,
    isolated_target                 BOOLEAN     NOT NULL DEFAULT TRUE,
    isolated_port                   INT,
    isolated_container              TEXT,
    -- RTO & RPO metrics (Part E)
    recovery_start_time             TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    recovery_completion_time        TIMESTAMPTZ,
    actual_rto_ms                   BIGINT      NOT NULL DEFAULT 0,
    requested_recovery_timestamp    TIMESTAMPTZ,
    latest_recoverable_lsn          TEXT,
    potential_data_loss_exposure    TEXT        NOT NULL DEFAULT 'unknown',
    verified_recovery_point         TEXT,
    backup_id                       TEXT,
    backup_age_seconds              BIGINT      NOT NULL DEFAULT 0,
    -- Result & error
    verification_summary            JSONB       NOT NULL DEFAULT '{}'::jsonb,
    error_message                   TEXT,
    updated_at                      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_recovery_ops_cluster_id ON recovery_operations(cluster_id);
CREATE INDEX IF NOT EXISTS idx_recovery_ops_state      ON recovery_operations(state);
CREATE INDEX IF NOT EXISTS idx_recovery_ops_started    ON recovery_operations(recovery_start_time DESC);

CREATE TABLE IF NOT EXISTS recovery_transitions (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    recovery_id     UUID        NOT NULL REFERENCES recovery_operations(id) ON DELETE CASCADE,
    from_state      TEXT        NOT NULL,
    to_state        TEXT        NOT NULL,
    message         TEXT        NOT NULL,
    details         JSONB       NOT NULL DEFAULT '{}'::jsonb,
    transitioned_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_recovery_transitions_recovery_id ON recovery_transitions(recovery_id);

CREATE TABLE IF NOT EXISTS consistency_reports (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id          TEXT        NOT NULL DEFAULT 'recoverx-default',
    recovery_id         UUID        REFERENCES recovery_operations(id) ON DELETE SET NULL,
    overall_consistent  BOOLEAN     NOT NULL DEFAULT FALSE,
    physical_consistent BOOLEAN     NOT NULL DEFAULT FALSE,
    logical_consistent  BOOLEAN     NOT NULL DEFAULT FALSE,
    checks              JSONB       NOT NULL DEFAULT '[]'::jsonb,
    summary             TEXT,
    checked_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_consistency_reports_cluster ON consistency_reports(cluster_id, checked_at DESC);
