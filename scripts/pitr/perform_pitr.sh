#!/usr/bin/env bash
# =============================================================================
# scripts/pitr/perform_pitr.sh
# Executes pgBackRest Point-in-Time Recovery to a target directory or node.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"
TARGET_DIR="${2:-/var/lib/postgresql/data_pitr}"
RECOVERY_TYPE="${3:-time}" # 'time', 'name', 'xid', 'lsn'
TARGET_VALUE="${4:-}"
TARGET_ACTION="${5:-promote}" # 'promote' or 'pause'

echo "================================================================="
echo "       RecoverX PITR: Executing Point-in-Time Recovery           "
echo "================================================================="
echo "Stanza:           ${STANZA}"
echo "Container:        ${CONTAINER}"
echo "Target Directory: ${TARGET_DIR}"
echo "Target Type:      ${RECOVERY_TYPE}"
echo "Target Value:     ${TARGET_VALUE}"
echo "Target Action:    ${TARGET_ACTION}"
echo ""

# Build pgBackRest restore command arguments
PGBACKREST_ARGS="--stanza=${STANZA} --pg1-path=${TARGET_DIR} --target-action=${TARGET_ACTION}"

case "${RECOVERY_TYPE}" in
    time)
        PGBACKREST_ARGS="${PGBACKREST_ARGS} --type=time --target=\"${TARGET_VALUE}\""
        ;;
    name)
        PGBACKREST_ARGS="${PGBACKREST_ARGS} --type=name --target=\"${TARGET_VALUE}\""
        ;;
    xid)
        PGBACKREST_ARGS="${PGBACKREST_ARGS} --type=xid --target=\"${TARGET_VALUE}\""
        ;;
    lsn)
        PGBACKREST_ARGS="${PGBACKREST_ARGS} --type=lsn --target=\"${TARGET_VALUE}\""
        ;;
    immediate)
        PGBACKREST_ARGS="${PGBACKREST_ARGS} --type=immediate"
        ;;
esac

echo ">> Executing restore command inside container:"
echo "pgbackrest ${PGBACKREST_ARGS} restore"

docker exec "${CONTAINER}" bash -c "
    mkdir -p ${TARGET_DIR}
    chown -R postgres:postgres ${TARGET_DIR}
    chmod 700 ${TARGET_DIR}
    pgbackrest ${PGBACKREST_ARGS} restore
"

echo ""
echo ">> PITR restore completed into ${TARGET_DIR}."
echo ">> You can now start PostgreSQL against ${TARGET_DIR} to replay WAL files up to the target."
echo ">>> SUCCESS: PITR Base Backup and WAL configuration ready for startup. <<<"
