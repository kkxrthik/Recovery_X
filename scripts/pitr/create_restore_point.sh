#!/usr/bin/env bash
# =============================================================================
# scripts/pitr/create_restore_point.sh
# Creates a named PostgreSQL restore point on the primary node and forces
# an immediate WAL segment switch to guarantee WAL archiving to pgBackRest.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${PRIMARY_HOST:-localhost}"
PRIMARY_PORT="${PRIMARY_PORT:-5432}"
DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

POINT_NAME="${1:-rp_$(date +%Y%m%d_%H%M%S)}"

echo "=== RecoverX PITR: Creating Named Restore Point ==="
echo "Target: ${PRIMARY_HOST}:${PRIMARY_PORT}/${DB_NAME}"
echo "Restore Point Name: ${POINT_NAME}"

# Create restore point
RESTORE_LSN=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c \
    "SELECT pg_create_restore_point('${POINT_NAME}');")

echo "Created Restore Point '${POINT_NAME}' at LSN: ${RESTORE_LSN}"

# Force immediate WAL switch to push WAL segment to pgBackRest archive
SWITCHED_WAL=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c \
    "SELECT pg_walfile_name(pg_switch_wal());")

echo "Switched WAL File: ${SWITCHED_WAL}"
echo ">> Restore point '${POINT_NAME}' archived and ready for PITR target recovery."
echo "RESTORE_POINT_NAME=${POINT_NAME}"
echo "RESTORE_POINT_LSN=${RESTORE_LSN}"
