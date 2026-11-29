-- Table: replication_test
CREATE TABLE IF NOT EXISTS replication_test (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    seq_num BIGSERIAL,
    payload TEXT NOT NULL,
    client_timestamp TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    inserted_by VARCHAR(100) NOT NULL DEFAULT 'verification-tool'
);

CREATE INDEX IF NOT EXISTS idx_repl_test_seq ON replication_test (seq_num DESC);
CREATE INDEX IF NOT EXISTS idx_repl_test_ts ON replication_test (client_timestamp DESC);

-- Table: backups
CREATE TABLE IF NOT EXISTS backups (
    id VARCHAR(64) PRIMARY KEY,
    backup_type VARCHAR(20) NOT NULL CHECK (backup_type IN ('full', 'diff', 'incr')),
    status VARCHAR(50) NOT NULL DEFAULT 'completed',
    start_lsn VARCHAR(64) NOT NULL,
    stop_lsn VARCHAR(64) NOT NULL,
    start_time TIMESTAMPTZ NOT NULL,
    stop_time TIMESTAMPTZ NOT NULL,
    backup_size_bytes BIGINT NOT NULL,
    database_size_bytes BIGINT NOT NULL,
    repo_path TEXT NOT NULL,
    verified BOOLEAN NOT NULL DEFAULT false,
    verified_at TIMESTAMPTZ,
    details JSONB DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_backups_created_at ON backups (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_backups_type ON backups (backup_type);
