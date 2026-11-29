#!/usr/bin/env bash
# =============================================================================
# scripts/replication/inspect_stat_replication.sh
# Inspects pg_stat_replication view on the primary node.
# Displays active streaming connections, sync state, and LSN positions.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${1:-localhost}"
PRIMARY_PORT="${2:-5432}"
DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "=== RecoverX: Primary pg_stat_replication Inspection ==="
echo "Node: ${PRIMARY_HOST}:${PRIMARY_PORT}"
echo ""

psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << 'EOF'
\x on
SELECT
    pid,
    usename,
    application_name,
    client_addr,
    client_port,
    backend_start,
    state,
    sync_state,
    sync_priority,
    sent_lsn,
    write_lsn,
    flush_lsn,
    replay_lsn,
    write_lag,
    flush_lag,
    replay_lag
FROM pg_stat_replication;
\x off

-- Summary Table View
SELECT
    application_name,
    client_addr,
    state,
    sync_state,
    sent_lsn,
    replay_lsn,
    pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn) AS replay_lag_bytes,
    replay_lag
FROM pg_stat_replication;
EOF
