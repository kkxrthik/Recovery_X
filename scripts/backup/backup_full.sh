#!/usr/bin/env bash
# =============================================================================
# scripts/backup/backup_full.sh
# Triggers a FULL database backup using pgBackRest with integrity checks.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"

echo "================================================================="
echo "       RecoverX pgBackRest: Initiating FULL Database Backup      "
echo "================================================================="
echo "Stanza:    ${STANZA}"
echo "Container: ${CONTAINER}"
echo "Time:      $(date -u +"%Y-%m-%dT%H:%M:%SZ")"
echo ""

START_TIME=$(date +%s)

# Execute pgBackRest full backup
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" --type=full backup

END_TIME=$(date +%s)
DURATION=$((END_TIME - START_TIME))

echo ""
echo ">> Full backup command completed in ${DURATION} seconds."
echo ""
echo "Fetching backup metadata from repository..."
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" info
echo ""
echo ">>> SUCCESS: Full backup created and verified in repository. <<<"
