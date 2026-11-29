#!/usr/bin/env bash
# =============================================================================
# scripts/pitr/prepare_pitr.sh
# Prepares PostgreSQL recovery configuration for Point-in-Time Recovery (PITR).
# Supports timestamp targets, transaction IDs (XID), and named restore points.
# =============================================================================

set -euo pipefail

TARGET_DIR="${1:-/var/lib/postgresql/data_pitr}"
RECOVERY_TYPE="${2:-time}" # 'time', 'name', 'xid', 'lsn', or 'immediate'
RECOVERY_TARGET="${3:-}"
TARGET_ACTION="${4:-promote}" # 'promote' or 'pause'

echo "================================================================="
echo "       RecoverX PITR: Recovery Configuration Generator           "
echo "================================================================="
echo "Target Directory: ${TARGET_DIR}"
echo "Recovery Type:    ${RECOVERY_TYPE}"
echo "Recovery Target:  ${RECOVERY_TARGET}"
echo "Target Action:    ${TARGET_ACTION}"
echo ""

mkdir -p "${TARGET_DIR}"
chmod 700 "${TARGET_DIR}"

CONFIG_FILE="${TARGET_DIR}/postgresql.auto.conf"

echo "# =============================================================================" > "${CONFIG_FILE}"
echo "# RecoverX PITR Recovery Parameters — Generated $(date -u)" >> "${CONFIG_FILE}"
echo "# =============================================================================" >> "${CONFIG_FILE}"

# Archive restore command to fetch missing WAL segments from pgBackRest repository
echo "restore_command = 'pgbackrest --stanza=recoverx archive-get %f \"%p\"'" >> "${CONFIG_FILE}"
echo "recovery_target_action = '${TARGET_ACTION}'" >> "${CONFIG_FILE}"

case "${RECOVERY_TYPE}" in
    time)
        if [ -z "${RECOVERY_TARGET}" ]; then
            echo "ERROR: Target timestamp required for recovery type 'time' (e.g. '2026-11-09 12:00:00 UTC')"
            exit 1
        fi
        echo "recovery_target_time = '${RECOVERY_TARGET}'" >> "${CONFIG_FILE}"
        ;;
    name)
        if [ -z "${RECOVERY_TARGET}" ]; then
            echo "ERROR: Restore point name required for recovery type 'name'"
            exit 1
        fi
        echo "recovery_target_name = '${RECOVERY_TARGET}'" >> "${CONFIG_FILE}"
        ;;
    xid)
        if [ -z "${RECOVERY_TARGET}" ]; then
            echo "ERROR: Transaction ID required for recovery type 'xid'"
            exit 1
        fi
        echo "recovery_target_xid = '${RECOVERY_TARGET}'" >> "${CONFIG_FILE}"
        ;;
    lsn)
        if [ -z "${RECOVERY_TARGET}" ]; then
            echo "ERROR: WAL LSN required for recovery type 'lsn' (e.g. '0/16B2A80')"
            exit 1
        fi
        echo "recovery_target_lsn = '${RECOVERY_TARGET}'" >> "${CONFIG_FILE}"
        ;;
    immediate)
        echo "recovery_target = 'immediate'" >> "${CONFIG_FILE}"
        ;;
    *)
        echo "ERROR: Unsupported recovery type '${RECOVERY_TYPE}'. Choose from: time, name, xid, lsn, immediate"
        exit 1
        ;;
esac

# Create recovery signal file (tells PostgreSQL 12+ to start in recovery mode)
touch "${TARGET_DIR}/recovery.signal"

echo ">> Generated ${CONFIG_FILE}:"
cat "${CONFIG_FILE}"
echo ">> Created ${TARGET_DIR}/recovery.signal"
echo ">>> SUCCESS: PITR infrastructure configuration prepared! <<<"
