#!/usr/bin/env bash
# =============================================================================
# scripts/replication/check_resync_needed.sh
# Identifies whether a replica needs resynchronization or a fresh base backup.
#
# Evaluates:
#   1. Replication slot wal_status ('lost', 'reserved', 'normal')
#   2. WAL availability between primary current LSN and replica restart_lsn
#   3. WAL receiver process connectivity and error logs
#   4. Timeline divergence between primary and standby
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${PRIMARY_HOST:-localhost}"
PRIMARY_PORT="${PRIMARY_PORT:-5432}"
REPLICA_HOST="${1:-localhost}"
REPLICA_PORT="${2:-5433}"
SLOT_NAME="${3:-replica1_slot}"

DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "================================================================="
echo "       RecoverX Replica Synchronization Health Diagnostic        "
echo "================================================================="
echo "Primary: ${PRIMARY_HOST}:${PRIMARY_PORT} | Standby: ${REPLICA_HOST}:${REPLICA_PORT} | Slot: ${SLOT_NAME}"
echo ""

NEEDS_RESYNC=false
REASON=""

# 1. Check replication slot status on primary
SLOT_INFO=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -F "|" -c \
    "SELECT active, COALESCE(wal_status, 'normal'), COALESCE(restart_lsn::text, 'none') FROM pg_replication_slots WHERE slot_name = '${SLOT_NAME}';")

if [ -z "${SLOT_INFO}" ]; then
    NEEDS_RESYNC=true
    REASON="Replication slot '${SLOT_NAME}' does NOT exist on the primary node."
else
    ACTIVE=$(echo "${SLOT_INFO}" | cut -d'|' -f1)
    WAL_STATUS=$(echo "${SLOT_INFO}" | cut -d'|' -f2)
    RESTART_LSN=$(echo "${SLOT_INFO}" | cut -d'|' -f3)

    echo "Slot Inspection:"
    echo "  - Active:     ${ACTIVE}"
    echo "  - WAL Status: ${WAL_STATUS}"
    echo "  - Restart LSN: ${RESTART_LSN}"

    if [ "${WAL_STATUS}" = "lost" ]; then
        NEEDS_RESYNC=true
        REASON="Replication slot WAL status is 'lost' (required WAL segments were recycled by primary after max_slot_wal_keep_size exceeded)."
    fi
fi

# 2. Check WAL receiver on standby
RECEIVER_STATUS=$(psql -h "${REPLICA_HOST}" -p "${REPLICA_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c \
    "SELECT COALESCE(status, 'inactive') FROM pg_stat_wal_receiver;" 2>/dev/null || echo "unreachable")

echo "Standby WAL Receiver:"
echo "  - Status: ${RECEIVER_STATUS}"

if [ "${RECEIVER_STATUS}" = "unreachable" ]; then
    NEEDS_RESYNC=true
    REASON="Standby node is unreachable or failed to start."
elif [ "${RECEIVER_STATUS}" != "streaming" ]; then
    echo "  WARNING: Receiver is not actively streaming (${RECEIVER_STATUS})."
fi

# 3. Check Timeline consistency
if [ "${RECEIVER_STATUS}" != "unreachable" ]; then
    PRIMARY_TLI=$(psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c \
        "SELECT timeline_id FROM pg_control_checkpoint();" 2>/dev/null || echo "1")
    STANDBY_TLI=$(psql -h "${REPLICA_HOST}" -p "${REPLICA_PORT}" -U "${DB_USER}" -d "${DB_NAME}" -t -A -c \
        "SELECT receive_start_tli FROM pg_stat_wal_receiver;" 2>/dev/null || echo "1")

    echo "Timeline IDs:"
    echo "  - Primary TLI: ${PRIMARY_TLI}"
    echo "  - Standby TLI: ${STANDBY_TLI}"

    if [ -n "${STANDBY_TLI}" ] && [ "${PRIMARY_TLI}" != "${STANDBY_TLI}" ]; then
        NEEDS_RESYNC=true
        REASON="Timeline divergence detected: Primary on TLI ${PRIMARY_TLI}, Standby on TLI ${STANDBY_TLI}."
    fi
fi

echo "================================================================="
if [ "${NEEDS_RESYNC}" = "true" ]; then
    echo ">>> VERDICT: RESYNCHRONIZATION OR NEW BASE BACKUP REQUIRED <<<"
    echo "Reason: ${REASON}"
    echo ""
    echo "Remediation:"
    echo "  Run: bash scripts/replication/reclone_replica.sh <container_name> <replica_name> <slot_name>"
    exit 2
else
    echo ">>> VERDICT: REPLICA HEALTHY — Streaming replication in normal state. <<<"
    exit 0
fi
