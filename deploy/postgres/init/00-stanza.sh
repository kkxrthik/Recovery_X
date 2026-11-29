#!/usr/bin/env bash
# =============================================================================
# RecoverX — pgBackRest Stanza Initialization (00-stanza.sh)
# Ensures stanza 'recoverx' is created during container init so archive-push
# succeeds on the first WAL switch.
# =============================================================================

set -euo pipefail

echo ">> Initializing pgBackRest stanza 'recoverx'..."
pgbackrest --stanza=recoverx stanza-create || echo ">> Stanza creation will retry after server startup."
