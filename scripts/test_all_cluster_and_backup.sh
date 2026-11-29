#!/usr/bin/env bash
# =============================================================================
# scripts/test_all_cluster_and_backup.sh
# Master End-to-End Test Suite for RecoverX Prompt 2:
#   1. PostgreSQL Primary + 2 Replicas Cluster Readiness
#   2. Real Streaming Replication & LSN Lag Verification
#   3. Replica Downtime, Catchup, and Resumption
#   4. pgBackRest Stanza Creation & Full/Diff/Incr Backups
#   5. WAL Archiving and Continuous Monitoring
#   6. Backup Integrity Check & Isolated Restore Validation
#   7. PITR Preparation & Target Boundary Simulation
# =============================================================================

set -euo pipefail

echo "================================================================="
echo "  RecoverX — Master PostgreSQL Cluster & Backup Test Pipeline    "
echo "================================================================="

# Step 1: Insert test data on Primary
echo ""
echo ">>> STEP 1: Inserting Test Data on Primary <<<"
bash scripts/replication/insert_test_data.sh localhost 5432 recoverx recoverx 20

# Step 2: Verify streaming replication reaches both replicas
echo ""
echo ">>> STEP 2: Verifying Streaming Replication on Replica1 and Replica2 <<<"
bash scripts/replication/verify_replication.sh

# Step 3: Inspect pg_stat_replication
echo ""
echo ">>> STEP 3: Inspecting pg_stat_replication on Primary <<<"
bash scripts/replication/inspect_stat_replication.sh

# Step 4: Compare WAL LSN Positions
echo ""
echo ">>> STEP 4: Comparing WAL LSN Positions Across Nodes <<<"
bash scripts/replication/compare_wal_lsn.sh

# Step 5: Test Replica Restart & Replication Catchup
echo ""
echo ">>> STEP 5: Testing Replica Stop, Outage Writes, and Replication Resumption <<<"
bash scripts/replication/test_replica_restart.sh recoverx-postgres-replica2 5434

# Step 6: Create pgBackRest Full and Incremental Backups
echo ""
echo ">>> STEP 6: Creating pgBackRest Backups (Full & Incremental) <<<"
bash scripts/backup/init_stanza.sh
bash scripts/backup/backup_full.sh
bash scripts/replication/insert_test_data.sh localhost 5432 recoverx recoverx 10
bash scripts/backup/backup_incr.sh

# Step 7: Verify Backup Integrity & WAL Archiving
echo ""
echo ">>> STEP 7: Verifying Backup Integrity & Continuous WAL Archiving <<<"
bash scripts/backup/verify_backup.sh
bash scripts/backup/monitor_wal_archive.sh

# Step 8: Test Restore in Staging Environment
echo ""
echo ">>> STEP 8: Testing Non-Destructive Restore from pgBackRest Repository <<<"
bash scripts/backup/test_restore.sh

# Step 9: Test PITR Restore Point Creation
echo ""
echo ">>> STEP 9: Creating PITR Named Restore Point <<<"
bash scripts/pitr/create_restore_point.sh "test_pipeline_checkpoint"

echo ""
echo "================================================================="
echo "  >>> ALL RECOVERX CLUSTER & BACKUP TESTS COMPLETED SUCCESSFULLY! <<<"
echo "================================================================="
