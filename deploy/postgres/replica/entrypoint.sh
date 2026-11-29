#!/usr/bin/env bash
# =============================================================================
# RecoverX — PostgreSQL Replica Node Bootstrap Entrypoint
# Automates pg_basebackup initialization, replication slot assignment,
# standby.signal creation, and standby startup.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${POSTGRES_PRIMARY_HOST:-postgres-primary}"
PRIMARY_PORT="${POSTGRES_PRIMARY_PORT:-5432}"
REPL_USER="${POSTGRES_REPLICATION_USER:-replicator}"
REPL_PASS="${POSTGRES_REPLICATION_PASSWORD:-repl_pass_secure}"
REPLICA_NAME="${REPLICA_NAME:-replica1}"
REPLICA_SLOT="${REPLICA_SLOT:-replica1_slot}"
DATA_DIR="/var/lib/postgresql/data"

export PGPASSWORD="${REPL_PASS}"

# Check if data directory is already initialized
if [ ! -s "${DATA_DIR}/PG_VERSION" ]; then
    echo ">> [${REPLICA_NAME}] Empty data directory detected. Waiting for primary (${PRIMARY_HOST}:${PRIMARY_PORT})..."

    until pg_isready -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${REPL_USER}"; do
        echo ">> [${REPLICA_NAME}] Primary not ready yet. Retrying in 2 seconds..."
        sleep 2
    done

    echo ">> [${REPLICA_NAME}] Primary is reachable. Running pg_basebackup with slot '${REPLICA_SLOT}'..."

    # Ensure target data directory is empty and properly permitted
    rm -rf "${DATA_DIR:?}"/*
    chmod 700 "${DATA_DIR}"

    # Perform physical base backup with WAL streaming (-Xs) and replication config generation (-R)
    pg_basebackup \
        -h "${PRIMARY_HOST}" \
        -p "${PRIMARY_PORT}" \
        -U "${REPL_USER}" \
        -D "${DATA_DIR}" \
        -Fp \
        -Xs \
        -P \
        -R \
        -S "${REPLICA_SLOT}"

    echo ">> [${REPLICA_NAME}] Base backup completed. Configuring connection and slot parameters..."

    cat >> "${DATA_DIR}/postgresql.auto.conf" << EOF

# RecoverX Standby Connection Configuration
primary_conninfo = 'host=${PRIMARY_HOST} port=${PRIMARY_PORT} user=${REPL_USER} password=${REPL_PASS} application_name=${REPLICA_NAME}'
primary_slot_name = '${REPLICA_SLOT}'
EOF

    touch "${DATA_DIR}/standby.signal"
    chmod 700 "${DATA_DIR}"
    echo ">> [${REPLICA_NAME}] Standby signal and auto.conf created successfully."
else
    echo ">> [${REPLICA_NAME}] Existing database cluster found in ${DATA_DIR}. Resuming standby mode..."
    # Ensure standby.signal exists
    touch "${DATA_DIR}/standby.signal"
fi

echo ">> [${REPLICA_NAME}] Starting PostgreSQL Standby server..."
exec docker-entrypoint.sh postgres -c config_file=/etc/postgresql/postgresql.conf
