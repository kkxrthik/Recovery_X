#!/usr/bin/env bash
# =============================================================================
# scripts/replication/test_replica_restart.sh
# Tests replica downtime, disconnected WAL buffer accumulation, restart,
# and streaming replication resumption.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${PRIMARY_HOST:-localhost}"
PRIMARY_PORT="${PRIMARY_PORT:-5432}"
TARGET_CONTAINER="${1:-recoverx-postgres-replica2}"
REPLICA_PORT="${2:-5434}"

DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "================================================================="
echo "   RecoverX Replication Resilience: Replica Stop & Resume Test   "
echo "================================================================="

echo "1. Checking initial replication status..."
bash scripts/replication/compare_wal_lsn.sh

echo ""
echo "2. Stopping replica container '${TARGET_CONTAINER}'..."
docker stop "${TARGET_CONTAINER}"

echo ">> Replica stopped. Waiting 3 seconds..."
sleep 3

echo ""
echo "3. Generating write activity on primary while replica is offline..."
BATCH_OUTAGE="outage-write-$(date +%s)"
psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << EOF
INSERT INTO recoverx.replication_test (payload, inserted_by)
SELECT 
    '${BATCH_OUTAGE}: payload #' || g || ' written during replica outage',
    'test_replica_restart.sh'
FROM generate_series(1, 25) AS g;
EOF

PRIMARY_POST_OUTAGE_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_current_wal_lsn();")
echo ">> Generated 25 transactions on primary. Primary WAL LSN: ${PRIMARY_POST_OUTAGE_LSN}"

echo ""
echo "4. Inspecting replication slots on primary during outage..."
psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -c "SELECT slot_name, active, restart_lsn, confirmed_flush_lsn FROM pg_replication_slots;"

echo ""
echo "5. Restarting replica container '${TARGET_CONTAINER}'..."
docker start "${TARGET_CONTAINER}"

echo ">> Waiting for replica database to accept connections..."
until pg_isready -h localhost -p "${REPLICA_PORT}" -U "${DB_USER}"; do
    echo ">> Waiting for ${TARGET_CONTAINER} to become ready..."
    sleep 2
done

echo ""
echo "6. Polling until replica catches up with primary LSN..."
MAX_ATTEMPTS=20
ATTEMPT=1
SYNCED=false

while [ ${ATTEMPT} -le ${MAX_ATTEMPTS} ]; do
    REPL_REPLAY_LSN=$(psql -h localhost -p "${REPLICA_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT COALESCE(pg_last_wal_replay_lsn()::text, '0/0');" 2>/dev/null || echo "0/0")
    BYTE_LAG=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_wal_lsn_diff('${PRIMARY_POST_OUTAGE_LSN}', '${REPL_REPLAY_LSN}');" 2>/dev/null || echo "999999")

    echo "Attempt ${ATTEMPT}/${MAX_ATTEMPTS}: Replica Replay LSN=${REPL_REPLAY_LSN}, Remaining Lag=${BYTE_LAG} bytes"

    if [ "${BYTE_LAG}" -le 0 ]; then
        SYNCED=true
        break
    fi

    ATTEMPT=$((ATTEMPT + 1))
    sleep 1
done

if [ "${SYNCED}" = "true" ]; then
    echo ""
    echo ">> Replication successfully resumed! Replica caught up completely."
    echo "7. Verifying data integrity on restarted replica..."
    REPL_COUNT=$(psql -h localhost -p "${REPLICA_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT count(*) FROM recoverx.replication_test WHERE payload LIKE '${BATCH_OUTAGE}%';")
    echo ">> Records replicated from outage batch: ${REPL_COUNT} / 25"
    if [ "${REPL_COUNT}" -eq 25 ]; then
        echo ">>> SUCCESS: Full replication recovery confirmed! <<<"
    else
        echo ">>> FAILURE: Partial replication caught (${REPL_COUNT}/25)! <<<"
        exit 1
    fi
else
    echo ">>> TIMEOUT: Replica failed to catch up within threshold. <<<"
    exit 1
fi
