#!/usr/bin/env bash
# =============================================================================
# scripts/backup/init_stanza.sh
# Initializes the pgBackRest stanza 'recoverx' and runs initial validation check.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
CONTAINER="${1:-recoverx-postgres-primary}"

echo "================================================================="
echo "       RecoverX pgBackRest Stanza Initialization: ${STANZA}       "
echo "================================================================="

echo "1. Creating stanza '${STANZA}' on container '${CONTAINER}'..."
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" stanza-create

echo ""
echo "2. Validating stanza configuration and database connection..."
docker exec "${CONTAINER}" pgbackrest --stanza="${STANZA}" check

echo ""
echo ">>> SUCCESS: Stanza '${STANZA}' successfully created and verified! <<<"
