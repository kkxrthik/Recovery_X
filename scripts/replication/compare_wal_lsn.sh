#!/usr/bin/env bash
# =============================================================================
# scripts/replication/compare_wal_lsn.sh
# Compares WAL LSN positions across primary and all standby replicas.
# Calculates lag in bytes using pg_wal_lsn_diff.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${PRIMARY_HOST:-localhost}"
PRIMARY_PORT="${PRIMARY_PORT:-5432}"

REPLICA1_HOST="${REPLICA1_HOST:-localhost}"
REPLICA1_PORT="${REPLICA1_PORT:-5433}"

REPLICA2_HOST="${REPLICA2_HOST:-localhost}"
REPLICA2_PORT="${REPLICA2_PORT:-5434}"

DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "================================================================="
echo "             RecoverX WAL LSN Position Comparison                "
echo "================================================================="

# Fetch Primary current WAL insert and flush LSN
PRIMARY_CURRENT_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_current_wal_lsn();")
PRIMARY_INSERT_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_current_wal_insert_lsn();")

echo "Primary Current WAL LSN:        ${PRIMARY_CURRENT_LSN}"
echo "Primary Current WAL Insert LSN: ${PRIMARY_INSERT_LSN}"
echo "-----------------------------------------------------------------"

# Replica 1 LSN Positions
R1_RECEIVE_LSN=$(psql -h "${REPLICA1_HOST}" -p "${REPLICA1_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT COALESCE(pg_last_wal_receive_lsn()::text, '0/0');")
R1_REPLAY_LSN=$(psql -h "${REPLICA1_HOST}" -p "${REPLICA1_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT COALESCE(pg_last_wal_replay_lsn()::text, '0/0');")
R1_BYTE_LAG=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_wal_lsn_diff('${PRIMARY_CURRENT_LSN}', '${R1_REPLAY_LSN}');")

echo "Replica 1 (${REPLICA1_HOST}:${REPLICA1_PORT}):"
echo "  - Last Received LSN: ${R1_RECEIVE_LSN}"
echo "  - Last Replayed LSN: ${R1_REPLAY_LSN}"
echo "  - Total Lag (bytes): ${R1_BYTE_LAG} bytes"
echo "-----------------------------------------------------------------"

# Replica 2 LSN Positions
R2_RECEIVE_LSN=$(psql -h "${REPLICA2_HOST}" -p "${REPLICA2_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT COALESCE(pg_last_wal_receive_lsn()::text, '0/0');")
R2_REPLAY_LSN=$(psql -h "${REPLICA2_HOST}" -p "${REPLICA2_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT COALESCE(pg_last_wal_replay_lsn()::text, '0/0');")
R2_BYTE_LAG=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_wal_lsn_diff('${PRIMARY_CURRENT_LSN}', '${R2_REPLAY_LSN}');")

echo "Replica 2 (${REPLICA2_HOST}:${REPLICA2_PORT}):"
echo "  - Last Received LSN: ${R2_RECEIVE_LSN}"
echo "  - Last Replayed LSN: ${R2_REPLAY_LSN}"
echo "  - Total Lag (bytes): ${R2_BYTE_LAG} bytes"
echo "================================================================="

if [ "${R1_BYTE_LAG}" -eq 0 ] && [ "${R2_BYTE_LAG}" -eq 0 ]; then
    echo ">> Replication Status: Synchronized (0 bytes lag on all standbys)"
else
    echo ">> Replication Status: Lagging (Replica1=${R1_BYTE_LAG}B, Replica2=${R2_BYTE_LAG}B)"
fi
