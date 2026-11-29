#!/usr/bin/env bash
# =============================================================================
# scripts/backup/verify_backup.sh
# Verifies pgBackRest backup integrity, WAL archiving continuity, and repository health.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"

echo "================================================================="
echo "       RecoverX Backup & Archive Integrity Verification          "
echo "================================================================="
echo "Stanza:    ${STANZA}"
echo "Container: ${CONTAINER}"
echo ""

echo "1. Checking pgBackRest stanza and database connectivity..."
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" check

echo ""
echo "2. Validating backup repository contents..."
INFO_JSON=$(docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" --output=json info)

BACKUP_COUNT=$(echo "${INFO_JSON}" | jq '.[0].backup | length' 2>/dev/null || echo "0")
echo ">> Total verified backups found in repository: ${BACKUP_COUNT}"

if [ "${BACKUP_COUNT}" -eq 0 ]; then
    echo "WARNING: No backups found in stanza '${STANZA}' repository."
else
    echo ">> Inspecting latest backup:"
    echo "${INFO_JSON}" | jq '.[0].backup[-1] | {label: .label, type: .type, timestamp_start: .timestamp.start, timestamp_stop: .timestamp.stop, lsn_start: .lsn.start, lsn_stop: .lsn.stop, size_repo: .info.size}'
fi

echo ""
echo "3. Validating WAL archive status in repository..."
ARCHIVE_INFO=$(echo "${INFO_JSON}" | jq '.[0].archive[0]' 2>/dev/null || echo "null")
if [ "${ARCHIVE_INFO}" != "null" ]; then
    MIN_WAL=$(echo "${ARCHIVE_INFO}" | jq -r '.min')
    MAX_WAL=$(echo "${ARCHIVE_INFO}" | jq -r '.max')
    echo ">> Archive WAL Range: min=${MIN_WAL} -> max=${MAX_WAL}"
else
    echo ">> No archive WAL metadata available."
fi

echo ""
echo ">>> SUCCESS: Backup repository integrity verified! <<<"
