#!/usr/bin/env bash
# =============================================================================
# scripts/backup/backup_incr.sh
# Triggers an INCREMENTAL database backup using pgBackRest.
# Backs up all changes made since the last backup (FULL, DIFF, or INCR).
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"

echo "================================================================="
echo "   RecoverX pgBackRest: Initiating INCREMENTAL Database Backup   "
echo "================================================================="
echo "Stanza:    ${STANZA}"
echo "Container: ${CONTAINER}"
echo ""

docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" --type=incr backup

echo ""
echo ">> Incremental backup completed. Current repository status:"
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" info
