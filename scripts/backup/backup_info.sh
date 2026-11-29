#!/usr/bin/env bash
# =============================================================================
# scripts/backup/backup_info.sh
# Inspects pgBackRest repository info and formats backup manifests.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"
FORMAT="${2:-text}" # 'text' or 'json'

if [ "${FORMAT}" = "json" ]; then
    docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" --output=json info
else
    docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" info
fi
