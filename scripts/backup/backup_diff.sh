#!/usr/bin/env bash
# =============================================================================
# scripts/backup/backup_diff.sh
# Triggers a DIFFERENTIAL database backup using pgBackRest.
# Backs up all changes made since the last FULL backup.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"

echo "================================================================="
echo "   RecoverX pgBackRest: Initiating DIFFERENTIAL Database Backup  "
echo "================================================================="
echo "Stanza:    ${STANZA}"
echo "Container: ${CONTAINER}"
echo ""

docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" --type=diff backup

echo ""
echo ">> Differential backup completed. Current repository status:"
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" info
