#!/usr/bin/env bash
# =============================================================================
# scripts/replication/inspect_wal_receiver.sh
# Inspects pg_stat_wal_receiver view on a replica node.
# Displays receiver process status, LSNs, timelines, and primary connection info.
# =============================================================================

set -euo pipefail

REPLICA_HOST="${1:-localhost}"
REPLICA_PORT="${2:-5433}"
DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "=== RecoverX: Standby pg_stat_wal_receiver Inspection ==="
echo "Node: ${REPLICA_HOST}:${REPLICA_PORT}"
echo ""

psql -h "${REPLICA_HOST}" -p "${REPLICA_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << 'EOF'
\x on
SELECT
    pid,
    status,
    receive_start_lsn,
    receive_start_tli,
    written_lsn,
    flushed_lsn,
    received_tli,
    last_msg_send_time,
    last_msg_receipt_time,
    latest_end_lsn,
    latest_end_time,
    slot_name,
    sender_host,
    sender_port
FROM pg_stat_wal_receiver;
\x off

-- Replay and Receive LSN comparison on Standby
SELECT
    pg_last_wal_receive_lsn() AS last_receive_lsn,
    pg_last_wal_replay_lsn()  AS last_replay_lsn,
    pg_wal_lsn_diff(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn()) AS local_replay_lag_bytes,
    pg_last_xact_replay_timestamp() AS last_xact_replay_time,
    now() - pg_last_xact_replay_timestamp() AS replay_time_lag;
EOF
