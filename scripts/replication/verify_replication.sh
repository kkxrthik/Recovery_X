#!/usr/bin/env bash
# =============================================================================
# scripts/replication/verify_replication.sh
# Verifies data consistency across primary and both streaming replicas.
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
echo "        RecoverX Streaming Replication Verification Suite        "
echo "================================================================="

echo "1. Checking cluster connectivity and roles..."

PRIMARY_RECOVERY=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_is_in_recovery();")
REPLICA1_RECOVERY=$(psql -h "${REPLICA1_HOST}" -p "${REPLICA1_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_is_in_recovery();")
REPLICA2_RECOVERY=$(psql -h "${REPLICA2_HOST}" -p "${REPLICA2_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_is_in_recovery();")

echo " - Primary (${PRIMARY_HOST}:${PRIMARY_PORT})   : in_recovery=${PRIMARY_RECOVERY} (Expected: f)"
echo " - Replica 1 (${REPLICA1_HOST}:${REPLICA1_PORT}): in_recovery=${REPLICA1_RECOVERY} (Expected: t)"
echo " - Replica 2 (${REPLICA2_HOST}:${REPLICA2_PORT}): in_recovery=${REPLICA2_RECOVERY} (Expected: t)"

if [ "${PRIMARY_RECOVERY}" != "f" ]; then
    echo "ERROR: Primary is in recovery mode!"
    exit 1
fi

if [ "${REPLICA1_RECOVERY}" != "t" ] || [ "${REPLICA2_RECOVERY}" != "t" ]; then
    echo "ERROR: One or more replicas are NOT in recovery mode!"
    exit 1
fi

echo ""
echo "2. Querying row counts from all three nodes..."
PRIMARY_COUNT=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT count(*) FROM recoverx.replication_test;")
REPLICA1_COUNT=$(psql -h "${REPLICA1_HOST}" -p "${REPLICA1_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT count(*) FROM recoverx.replication_test;")
REPLICA2_COUNT=$(psql -h "${REPLICA2_HOST}" -p "${REPLICA2_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT count(*) FROM recoverx.replication_test;")

echo " - Primary row count  : ${PRIMARY_COUNT}"
echo " - Replica 1 row count: ${REPLICA1_COUNT}"
echo " - Replica 2 row count: ${REPLICA2_COUNT}"

if [ "${PRIMARY_COUNT}" != "${REPLICA1_COUNT}" ]; then
    echo "WARNING: Primary count (${PRIMARY_COUNT}) does NOT match Replica 1 count (${REPLICA1_COUNT})!"
    exit 1
fi

if [ "${PRIMARY_COUNT}" != "${REPLICA2_COUNT}" ]; then
    echo "WARNING: Primary count (${PRIMARY_COUNT}) does NOT match Replica 2 count (${REPLICA2_COUNT})!"
    exit 1
fi

echo ""
echo "3. Verifying latest record hash & sequence number across all nodes..."
QUERY="SELECT id, seq_num, payload, client_timestamp FROM recoverx.replication_test ORDER BY seq_num DESC LIMIT 1;"

PRIMARY_LATEST=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "${QUERY}")
REPLICA1_LATEST=$(psql -h "${REPLICA1_HOST}" -p "${REPLICA1_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "${QUERY}")
REPLICA2_LATEST=$(psql -h "${REPLICA2_HOST}" -p "${REPLICA2_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "${QUERY}")

echo " - Primary latest   : ${PRIMARY_LATEST}"
echo " - Replica 1 latest : ${REPLICA1_LATEST}"
echo " - Replica 2 latest : ${REPLICA2_LATEST}"

if [ "${PRIMARY_LATEST}" = "${REPLICA1_LATEST}" ] && [ "${PRIMARY_LATEST}" = "${REPLICA2_LATEST}" ]; then
    echo ""
    echo ">>> SUCCESS: All nodes are in PERFECT SYNC. Streaming replication verified! <<<"
else
    echo ""
    echo ">>> FAILURE: Data discrepancy detected between primary and replicas! <<<"
    exit 1
fi
