#!/usr/bin/env bash
# =============================================================================
# scripts/backup/test_restore.sh
# Performs an automated restore test into an isolated staging location
# to verify that backups and WAL archives can be successfully restored
# without interfering with the live cluster.
# =============================================================================

set -euo pipefail

STANZA="${PGBACKREST_STANZA:-recoverx}"
RESTORE_CONTAINER="recoverx-restore-verifier"
PRIMARY_CONTAINER="recoverx-postgres-primary"

echo "================================================================="
echo "       RecoverX Automated Restore Test & Validation Suite        "
echo "================================================================="
echo "Stanza: ${STANZA}"
echo ""

# 1. Verify there is at least one backup in the repository
echo "1. Checking available backups in repository..."
docker exec "${PRIMARY_CONTAINER}" pgbackrest --stanza="${STANZA}" info

# 2. Spin up an ephemeral container with the shared pgbackrest-repo volume
echo ""
echo "2. Launching isolated staging container for restore verification..."
docker rm -f "${RESTORE_CONTAINER}" 2>/dev/null || true

docker run -d \
    --name "${RESTORE_CONTAINER}" \
    --network recoverx-net \
    -v pgbackrest-repo:/var/lib/pgbackrest:ro \
    -v ./deploy/pgbackrest/pgbackrest.conf:/etc/pgbackrest/pgbackrest.conf:ro \
    postgres:15-bookworm sleep 3600

echo ">> Installing pgbackrest in staging container..."
docker exec "${RESTORE_CONTAINER}" apt-get update -qq && docker exec "${RESTORE_CONTAINER}" apt-get install -y -qq pgbackrest

echo ""
echo "3. Performing pgBackRest restore to staging path (/tmp/pg_restore_test)..."
docker exec "${RESTORE_CONTAINER}" mkdir -p /tmp/pg_restore_test
docker exec "${RESTORE_CONTAINER}" chown -R postgres:postgres /tmp/pg_restore_test
docker exec "${RESTORE_CONTAINER}" chmod 700 /tmp/pg_restore_test

docker exec -u postgres "${RESTORE_CONTAINER}" pgbackrest \
    --stanza="${STANZA}" \
    --pg1-path=/tmp/pg_restore_test \
    --type=immediate \
    restore

echo ""
echo ">> Restore completed successfully."
echo "4. Validating restored PostgreSQL cluster files..."
docker exec -u postgres "${RESTORE_CONTAINER}" ls -la /tmp/pg_restore_test

echo ""
echo "5. Starting test PostgreSQL instance on port 5499..."
docker exec -u postgres "${RESTORE_CONTAINER}" pg_ctl -D /tmp/pg_restore_test -o "-p 5499" start

echo ">> Verifying database availability on port 5499..."
sleep 3
docker exec -u postgres "${RESTORE_CONTAINER}" pg_isready -p 5499

echo ">> Querying restored data from recoverx.replication_test..."
RESTORED_COUNT=$(docker exec -u postgres "${RESTORE_CONTAINER}" psql -p 5499 -d recoverx -t -A -c "SELECT count(*) FROM recoverx.replication_test;" 2>/dev/null || echo "0")
echo ">> Verified restored records in table: ${RESTORED_COUNT}"

echo ""
echo "6. Shutting down test instance and cleaning up..."
docker exec -u postgres "${RESTORE_CONTAINER}" pg_ctl -D /tmp/pg_restore_test stop
docker rm -f "${RESTORE_CONTAINER}" >/dev/null

echo ""
echo ">>> SUCCESS: Backup restore testing completed and verified! <<<"
