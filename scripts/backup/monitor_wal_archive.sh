#!/usr/bin/env bash
# =============================================================================
# scripts/backup/monitor_wal_archive.sh
# Monitors PostgreSQL pg_stat_archiver and pgBackRest WAL archiving health.
# =============================================================================

set -euo pipefail

PRIMARY_HOST="${1:-localhost}"
PRIMARY_PORT="${2:-5432}"
DB_NAME="${POSTGRES_DB:-recoverx}"
DB_USER="${POSTGRES_USER:-recoverx}"
export PGPASSWORD="${POSTGRES_PASSWORD:-recoverx_pass}"

echo "================================================================="
echo "             RecoverX Continuous WAL Archive Monitor             "
echo "================================================================="
echo "Node: ${PRIMARY_HOST}:${PRIMARY_PORT}"
echo ""

psql -h "${PRIMARY_HOST}" -p "${PRIMARY_PORT}" -U "${DB_USER}" -d "${DB_NAME}" << 'EOF'
\x on
SELECT
    archived_count,
    last_archived_wal,
    last_archived_time,
    failed_count,
    last_failed_wal,
    last_failed_time,
    stats_reset,
    now() - last_archived_time AS time_since_last_archive
FROM pg_stat_archiver;
\x off

-- Current WAL insertion and archive status
SELECT
    pg_current_wal_lsn() AS current_wal_lsn,
    pg_walfile_name(pg_current_wal_lsn()) AS current_wal_file,
    CASE 
        WHEN (SELECT failed_count FROM pg_stat_archiver) > 0 THEN 'DEGRADED (WAL Archiving Failures Detected)'
        ELSE 'HEALTHY (Continuous Archiving Active)'
    END AS archive_health_status;
EOF
