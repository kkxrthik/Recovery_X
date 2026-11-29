-- =============================================================================
-- RecoverX — PostgreSQL Initialisation Script (01-init.sql)
-- Runs when the postgres-primary container is first created.
-- =============================================================================

-- ── Extensions ───────────────────────────────────────────────────────────────
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "pg_stat_statements";

-- ── Ensure Administrative Roles ───────────────────────────────────────────────
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_catalog.pg_roles WHERE rolname = 'postgres'
    ) THEN
        CREATE ROLE postgres WITH SUPERUSER LOGIN;
    END IF;
END
$$;

-- ── Dedicated Replication User ────────────────────────────────────────────────
-- Role used by streaming replicas to connect and stream WAL
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_catalog.pg_roles WHERE rolname = 'replicator'
    ) THEN
        CREATE ROLE replicator
            WITH LOGIN REPLICATION
            ENCRYPTED PASSWORD 'repl_pass_secure';
    END IF;
END
$$;

-- ── Dedicated Backup User (pgBackRest) ─────────────────────────────────────────
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_catalog.pg_roles WHERE rolname = 'pgbackrest'
    ) THEN
        CREATE ROLE pgbackrest
            WITH LOGIN SUPERUSER
            ENCRYPTED PASSWORD 'pgbackrest_pass_secure';
    END IF;
END
$$;

-- ── Physical Replication Slots ───────────────────────────────────────────────
-- Pre-create replication slots for both replica1 and replica2 so WAL retention
-- is guaranteed from cluster inception.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_replication_slots WHERE slot_name = 'replica1_slot'
    ) THEN
        PERFORM pg_create_physical_replication_slot('replica1_slot', true, false);
    END IF;

    IF NOT EXISTS (
        SELECT FROM pg_replication_slots WHERE slot_name = 'replica2_slot'
    ) THEN
        PERFORM pg_create_physical_replication_slot('replica2_slot', true, false);
    END IF;
END
$$;

-- ── Application Schema ────────────────────────────────────────────────────────
CREATE SCHEMA IF NOT EXISTS recoverx;

GRANT USAGE ON SCHEMA recoverx TO recoverx;
GRANT CREATE ON SCHEMA recoverx TO recoverx;

ALTER DEFAULT PRIVILEGES IN SCHEMA recoverx
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO recoverx;

ALTER DEFAULT PRIVILEGES IN SCHEMA recoverx
    GRANT USAGE, SELECT ON SEQUENCES TO recoverx;

ALTER ROLE recoverx SET search_path TO recoverx, public;

-- Grant permissions for query inspection
GRANT SELECT ON pg_stat_statements TO recoverx;

-- ── Tables ───────────────────────────────────────────────────────────────────

-- 1. Heartbeat table (used by health monitor)
CREATE TABLE IF NOT EXISTS recoverx.heartbeat (
    id         BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE recoverx.heartbeat IS
    'Written periodically by the health monitor to verify write path liveness.';

-- 2. Replication verification table (used by Part B verification suite)
CREATE TABLE IF NOT EXISTS recoverx.replication_test (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    seq_num          BIGSERIAL,
    payload          TEXT NOT NULL,
    client_timestamp TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    inserted_by      VARCHAR(100) NOT NULL DEFAULT 'verification-tool'
);

CREATE INDEX IF NOT EXISTS idx_repl_test_seq ON recoverx.replication_test (seq_num DESC);
CREATE INDEX IF NOT EXISTS idx_repl_test_ts ON recoverx.replication_test (client_timestamp DESC);

COMMENT ON TABLE recoverx.replication_test IS
    'Used by replication verification scripts to test end-to-end streaming latency and data propagation.';

-- 3. Backup metadata tracking table (used by Part C pgBackRest tracking)
CREATE TABLE IF NOT EXISTS recoverx.backups (
    id                  VARCHAR(64) PRIMARY KEY,
    backup_type         VARCHAR(20) NOT NULL CHECK (backup_type IN ('full', 'diff', 'incr')),
    status              VARCHAR(50) NOT NULL DEFAULT 'completed',
    start_lsn           VARCHAR(64) NOT NULL,
    stop_lsn            VARCHAR(64) NOT NULL,
    start_time          TIMESTAMPTZ NOT NULL,
    stop_time           TIMESTAMPTZ NOT NULL,
    backup_size_bytes   BIGINT NOT NULL,
    database_size_bytes BIGINT NOT NULL,
    repo_path           TEXT NOT NULL,
    verified            BOOLEAN NOT NULL DEFAULT false,
    verified_at         TIMESTAMPTZ,
    details             JSONB DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_backups_created_at ON recoverx.backups (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_backups_type ON recoverx.backups (backup_type);

COMMENT ON TABLE recoverx.backups IS
    'Tracks pgBackRest backup metadata, sizes, LSN intervals, and integrity verification state.';

-- ── Enable Quorum Synchronous Standby Replication ─────────────────────────────
-- Configures quorum sync policy on runtime start without blocking initial initdb
ALTER SYSTEM SET synchronous_standby_names = 'FIRST 1 (replica1, replica2)';
