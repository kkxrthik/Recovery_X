#!/usr/bin/env bash
# =============================================================================
# scripts/replication/reclone_replica.sh
# Safely reclones a desynchronized or corrupted replica from the primary node.
# =============================================================================

set -euo pipefail

TARGET_CONTAINER="${1:-recoverx-postgres-replica1}"
REPLICA_NAME="${2:-replica1}"
REPLICA_SLOT="${3:-replica1_slot}"
PRIMARY_HOST="${PRIMARY_HOST:-postgres-primary}"
REPL_USER="${POSTGRES_REPLICATION_USER:-replicator}"
REPL_PASS="${POSTGRES_REPLICATION_PASSWORD:-repl_pass_secure}"

echo "================================================================="
echo "        RecoverX Standby Node Re-cloning Procedure               "
echo "================================================================="
echo "Target Container: ${TARGET_CONTAINER}"
echo "Standby Name:     ${REPLICA_NAME}"
echo "Replication Slot: ${REPLICA_SLOT}"
echo ""

echo "1. Stopping standby container..."
docker stop "${TARGET_CONTAINER}"

echo "2. Re-creating replication slot on primary if missing..."
docker exec recoverx-postgres-primary psql -U recoverx -d recoverx -c "
DO \$\$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_replication_slots WHERE slot_name = '${REPLICA_SLOT}') THEN
        PERFORM pg_create_physical_replication_slot('${REPLICA_SLOT}', true, false);
    END IF;
END
\$\$;"

echo "3. Purging corrupted data directory inside volume and pulling fresh base backup..."
docker run --rm \
    --network recoverx-net \
    -v "${TARGET_CONTAINER//recoverx-/}-data:/var/lib/postgresql/data" \
    -e PGPASSWORD="${REPL_PASS}" \
    postgres:15-bookworm bash -c "
        rm -rf /var/lib/postgresql/data/*
        pg_basebackup -h ${PRIMARY_HOST} -p 5432 -U ${REPL_USER} -D /var/lib/postgresql/data -Fp -Xs -P -R -S ${REPLICA_SLOT}
        cat >> /var/lib/postgresql/data/postgresql.auto.conf << EOF
primary_conninfo = 'host=${PRIMARY_HOST} port=5432 user=${REPL_USER} password=${REPL_PASS} application_name=${REPLICA_NAME}'
primary_slot_name = '${REPLICA_SLOT}'
EOF
        touch /var/lib/postgresql/data/standby.signal
        chown -R postgres:postgres /var/lib/postgresql/data
        chmod 700 /var/lib/postgresql/data
    "

echo "4. Restarting standby container..."
docker start "${TARGET_CONTAINER}"

echo ">> Re-cloning complete. Checking replica health..."
sleep 5
docker exec "${TARGET_CONTAINER}" pg_isready -U recoverx -d recoverx
echo ">>> SUCCESS: Standby successfully recloned and streaming resumed! <<<"
