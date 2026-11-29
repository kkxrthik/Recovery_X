#!/usr/bin/env bash
# =============================================================================
# RecoverX — pg_hba.conf Bootstrap Script (02-hba.sh)
# Configures authentication rules for streaming replication, pgBackRest,
# and application access using SCRAM-SHA-256.
# =============================================================================

set -euo pipefail

HBA_FILE="${PGDATA}/pg_hba.conf"

echo ">> Appending replication, backup, and application rules to ${HBA_FILE}"

cat >> "${HBA_FILE}" << 'EOF'

# ---------------------------------------------------------------------------
# RecoverX Security Rules — Appended during container initialisation
# ---------------------------------------------------------------------------

# Allow replication connections for the dedicated replicator user via SCRAM-SHA-256
host    replication     replicator      0.0.0.0/0               scram-sha-256
host    replication     all             127.0.0.1/32            scram-sha-256

# Allow pgBackRest backup user
host    all             pgbackrest      0.0.0.0/0               scram-sha-256

# Allow application connections
host    all             recoverx        0.0.0.0/0               scram-sha-256

# Allow local Unix socket access for administrative and backup tools
local   all             all                                     trust

# Allow exporter / monitoring metrics collection
host    all             recoverx        172.0.0.0/8             scram-sha-256
EOF

echo ">> pg_hba.conf updated successfully."
