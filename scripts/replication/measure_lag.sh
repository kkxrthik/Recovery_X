#!/usr/bin/env bash
# =============================================================================
# scripts/replication/measure_lag.sh
# Measures replication lag in bytes and duration for all connected standbys.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${1:-localhost}"
PRIMARY_PORT="${2:-5432}"
DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "=== RecoverX Replication Lag Measurement ==="
echo "Polling Primary: ${PRIMARY_HOST}:${PRIMARY_PORT}..."
echo ""

psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << 'EOF'
SELECT
    application_name AS standby_name,
    client_addr,
    state,
    sync_state,
    pg_wal_lsn_diff(pg_current_wal_lsn(), sent_lsn) AS send_lag_bytes,
    pg_wal_lsn_diff(sent_lsn, write_lsn) AS write_lag_bytes,
    pg_wal_lsn_diff(write_lsn, flush_lsn) AS flush_lag_bytes,
    pg_wal_lsn_diff(flush_lsn, replay_lsn) AS replay_lag_bytes,
    pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn) AS total_replay_lag_bytes,
    COALESCE(EXTRACT(EPOCH FROM write_lag), 0) AS write_lag_seconds,
    COALESCE(EXTRACT(EPOCH FROM flush_lag), 0) AS flush_lag_seconds,
    COALESCE(EXTRACT(EPOCH FROM replay_lag), 0) AS replay_lag_seconds
FROM pg_stat_replication;
EOF
