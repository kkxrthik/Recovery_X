#!/usr/bin/env bash
# =============================================================================
# scripts/replication/insert_test_data.sh
# Inserts sequenced test transactions into PostgreSQL primary for replication testing.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${1:-localhost}"
PRIMARY_PORT="${2:-5432}"
DB_NAME="${3:-recoverx}"
DB_USER="${4:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

COUNT="${5:-10}"
BATCH_TAG="batch-$(date +%s)"

echo "=== RecoverX Replication Test: Data Insertion ==="
echo "Target Primary: ${PRIMARY_HOST}:${PRIMARY_PORT}/${DB_NAME}"
echo "Inserting ${COUNT} records with batch tag: ${BATCH_TAG}..."

# Fetch current WAL LSN before insertion
PRE_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_current_wal_lsn();")
echo "Primary WAL LSN before write: ${PRE_LSN}"

# Perform bulk insert in a single transaction with client timestamps
psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << EOF
BEGIN;
INSERT INTO recoverx.replication_test (payload, inserted_by)
SELECT 
    '${BATCH_TAG}: payload item ' || g || ' created at ' || clock_timestamp()::text,
    'insert_test_data.sh'
FROM generate_series(1, ${COUNT}) AS g;
COMMIT;
EOF

# Fetch current WAL LSN after insertion and row count
POST_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT pg_current_wal_lsn();")
TOTAL_ROWS=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c "SELECT count(*) FROM recoverx.replication_test;")

echo "Successfully inserted ${COUNT} rows."
echo "Primary WAL LSN after write:  ${POST_LSN}"
echo "Total records in primary table: ${TOTAL_ROWS}"
echo "BATCH_TAG=${BATCH_TAG}"
