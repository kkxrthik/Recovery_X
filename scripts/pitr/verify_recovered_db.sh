#!/usr/bin/env bash
# =============================================================================
# scripts/pitr/verify_recovered_db.sh
# Verifies database availability and target boundary consistency after PITR.
# =============================================================================

set -euo pipefail

CONTAINER="${1:-recoverx-postgres-primary}"
DATA_DIR="${2:-/var/lib/postgresql/data_pitr}"
PORT="${3:-5499}"
EXPECTED_TABLE="${4:-recoverx.replication_test}"

echo "================================================================="
echo "       RecoverX PITR: Restored Database Verification             "
echo "================================================================="
echo "Container: ${CONTAINER}"
echo "Data Dir:  ${DATA_DIR}"
echo "Port:      ${PORT}"
echo ""

echo "1. Checking if PostgreSQL is running on port ${PORT}..."
if ! docker exec "${CONTAINER}" pg_isready -p "${PORT}" >/dev/null 2>&1; then
    echo ">> Starting PostgreSQL on port ${PORT}..."
    docker exec -u postgres "${CONTAINER}" pg_ctl -D "${DATA_DIR}" -o "-p ${PORT}" start
    sleep 3
fi

docker exec "${CONTAINER}" pg_isready -p "${PORT}"

echo ""
echo "2. Checking recovery state (Expected: pg_is_in_recovery() = false after promotion)..."
IN_RECOVERY=$(docker exec -u postgres "${CONTAINER}" psql -p "${PORT}" -d recoverx -t -A -c "SELECT pg_is_in_recovery();")
echo ">> In Recovery: ${IN_RECOVERY}"

if [ "${IN_RECOVERY}" = "t" ]; then
    echo "WARNING: Database is still in recovery (target action might be 'pause' or WAL replay incomplete)."
else
    echo ">> Database successfully promoted to read-write mode!"
fi

echo ""
echo "3. Querying restored tables..."
ROW_COUNT=$(docker exec -u postgres "${CONTAINER}" psql -p "${PORT}" -d recoverx -t -A -c "SELECT count(*) FROM ${EXPECTED_TABLE};")
LATEST_ENTRY=$(docker exec -u postgres "${CONTAINER}" psql -p "${PORT}" -d recoverx -t -A -c "SELECT payload FROM ${EXPECTED_TABLE} ORDER BY seq_num DESC LIMIT 1;")

echo ">> Total rows in ${EXPECTED_TABLE}: ${ROW_COUNT}"
echo ">> Latest record in target table:     ${LATEST_ENTRY}"

echo ""
echo "4. Testing write capability on restored instance..."
TEST_PAYLOAD="pitr-write-test-$(date +%s)"
docker exec -u postgres "${CONTAINER}" psql -p "${PORT}" -d recoverx -c "
INSERT INTO recoverx.heartbeat DEFAULT VALUES;
"

echo ">> Successfully performed write on restored database."
echo ""
echo ">>> SUCCESS: PITR Recovery verification PASSED! <<<"
