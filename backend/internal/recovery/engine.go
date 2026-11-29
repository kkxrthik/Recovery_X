package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/consistency"
	"github.com/recoverx/recoverx/internal/coordination"
	"github.com/recoverx/recoverx/internal/failover"
	"github.com/recoverx/recoverx/internal/fencing"
	"github.com/recoverx/recoverx/internal/pitr"
)

var (
	ErrRecoveryInProgress = errors.New("a recovery operation is already in progress for this cluster")
	ErrNotFound           = errors.New("recovery operation not found")
	ErrConfirmRequired    = errors.New("recovery operation requires confirm:true")
	ErrNoLeadership       = errors.New("controller does not hold cluster leadership")
)

const etcdRecoveryPrefix = "/recoverx/recoveries/"

// Engine orchestrates database recovery, old-primary rejoin, replica rebuild, and PITR.
type Engine interface {
	Start(ctx context.Context) error
	Stop() error

	TriggerRecovery(ctx context.Context, clusterID string, req RecoveryRequest, initiatedBy string) (*Operation, error)
	TriggerPITR(ctx context.Context, clusterID string, req pitr.PITRRequest, initiatedBy string) (*Operation, error)

	GetRecovery(ctx context.Context, id string) (*Operation, error)
	ListRecoveries(ctx context.Context, clusterID string, limit int) ([]*Operation, error)
}

type engine struct {
	pool          *pgxpool.Pool
	logger        *slog.Logger
	clusterID     string
	etcdCli       *clientv3.Client
	coord         coordination.Coordinator
	fencer        fencing.FencingManager
	failoverEng   failover.Engine
	backupMgr     backup.BackupManager
	pitrMgr       pitr.PITRManager
	verifier      consistency.Verifier

	mu             sync.Mutex
	running        bool
	stopCh         chan struct{}
	activeRecovery *uuid.UUID
}

// NewEngine creates a fully wired Recovery Orchestration Engine.
func NewEngine(
	pool *pgxpool.Pool,
	logger *slog.Logger,
	clusterID string,
	etcdEndpoints []string,
	coord coordination.Coordinator,
	fencer fencing.FencingManager,
	failoverEng failover.Engine,
	backupMgr backup.BackupManager,
	pitrMgr pitr.PITRManager,
	verifier consistency.Verifier,
) Engine {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	if logger == nil {
		logger = slog.Default()
	}
	var cli *clientv3.Client
	if len(etcdEndpoints) > 0 {
		cli, _ = clientv3.New(clientv3.Config{
			Endpoints:   etcdEndpoints,
			DialTimeout: 3 * time.Second,
		})
	}
	return &engine{
		pool:        pool,
		logger:      logger.With(slog.String("component", "recovery_engine")),
		clusterID:   clusterID,
		etcdCli:     cli,
		coord:       coord,
		fencer:      fencer,
		failoverEng: failoverEng,
		backupMgr:   backupMgr,
		pitrMgr:     pitrMgr,
		verifier:    verifier,
		stopCh:      make(chan struct{}),
	}
}

func (e *engine) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return nil
	}
	e.running = true
	e.logger.Info("recovery orchestration engine started", slog.String("cluster_id", e.clusterID))
	go e.resumeInterrupted(ctx)
	return nil
}

func (e *engine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		return nil
	}
	close(e.stopCh)
	e.running = false
	if e.etcdCli != nil {
		_ = e.etcdCli.Close()
	}
	e.logger.Info("recovery orchestration engine stopped")
	return nil
}

func (e *engine) acquireLock(id uuid.UUID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeRecovery != nil {
		return fmt.Errorf("%w: active=%s", ErrRecoveryInProgress, e.activeRecovery)
	}
	e.activeRecovery = &id
	return nil
}

func (e *engine) releaseLock() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.activeRecovery = nil
}

// ─── Trigger Entry Points ─────────────────────────────────────────────────────

func (e *engine) TriggerRecovery(ctx context.Context, clusterID string, req RecoveryRequest, initiatedBy string) (*Operation, error) {
	if clusterID == "" {
		clusterID = e.clusterID
	}
	if !req.Confirm {
		return nil, ErrConfirmRequired
	}
	if req.TargetNodeID == "" && (req.RecoveryType == TypeOldPrimaryRejoin || req.RecoveryType == TypeReplicaRebuild) {
		return nil, errors.New("target_node_id is required")
	}
	if req.TargetNodeID == "" {
		req.TargetNodeID = pitr.DefaultIsolatedContainer
	}

	sourcePrimaryID := "primary-1"
	if e.failoverEng != nil {
		if cp, err := e.failoverEng.GetClusterPrimary(ctx, clusterID); err == nil && cp != nil {
			sourcePrimaryID = cp.PrimaryNodeID
		}
	}

	op := &Operation{
		ID:                        uuid.New(),
		ClusterID:                 clusterID,
		RecoveryType:              req.RecoveryType,
		TargetNodeID:              req.TargetNodeID,
		SourcePrimaryID:           sourcePrimaryID,
		State:                     StateRecoveryRequested,
		Checkpoint:                map[string]any{"required_tables": req.RequiredTables, "force_base_backup": req.ForceBaseBackup},
		MaxRetries:                3,
		RequestedBy:               initiatedBy,
		ApprovalConfirmed:         req.Confirm,
		IsolatedTarget:            req.RecoveryType == TypeBackupRestore || req.RecoveryType == TypePITR,
		BackupID:                  req.BackupID,
		RecoveryStartTime:         time.Now().UTC(),
		PotentialDataLossExposure: "unknown",
		UpdatedAt:                 time.Now().UTC(),
	}

	if err := e.acquireLock(op.ID); err != nil {
		return nil, err
	}
	if err := e.persistOperation(ctx, op); err != nil {
		e.releaseLock()
		return nil, err
	}

	go e.runOperation(context.Background(), op, nil)
	return op, nil
}

func (e *engine) TriggerPITR(ctx context.Context, clusterID string, req pitr.PITRRequest, initiatedBy string) (*Operation, error) {
	if clusterID == "" {
		clusterID = e.clusterID
	}
	if req.OverwriteProduction && !req.ApproveProductionReplace {
		return nil, pitr.ErrProductionOverwriteForbidden
	}

	// Validate PITR target synchronously so invalid timestamps / missing WAL fail fast with HTTP 400!
	if e.pitrMgr != nil {
		if _, _, err := e.pitrMgr.ValidateTarget(ctx, req); err != nil {
			return nil, err
		}
	}

	port := req.IsolatedPort
	if port == 0 {
		port = pitr.DefaultIsolatedPort
	}

	sourcePrimaryID := "primary-1"
	if e.failoverEng != nil {
		if cp, err := e.failoverEng.GetClusterPrimary(ctx, clusterID); err == nil && cp != nil {
			sourcePrimaryID = cp.PrimaryNodeID
		}
	}

	op := &Operation{
		ID:                         uuid.New(),
		ClusterID:                  clusterID,
		RecoveryType:               TypePITR,
		TargetNodeID:               pitr.DefaultIsolatedContainer,
		SourcePrimaryID:            sourcePrimaryID,
		State:                      StateRecoveryRequested,
		Checkpoint:                 map[string]any{"target_lsn": req.TargetLSN, "required_tables": req.RequiredTables},
		MaxRetries:                 2,
		RequestedBy:                initiatedBy,
		ApprovalConfirmed:          true,
		IsolatedTarget:             true,
		IsolatedPort:               port,
		IsolatedContainer:          pitr.DefaultIsolatedContainer,
		RecoveryStartTime:          time.Now().UTC(),
		RequestedRecoveryTimestamp: req.TargetTime,
		BackupID:                   req.BackupID,
		PotentialDataLossExposure:  "evaluating",
		UpdatedAt:                  time.Now().UTC(),
	}

	if err := e.acquireLock(op.ID); err != nil {
		return nil, err
	}
	if err := e.persistOperation(ctx, op); err != nil {
		e.releaseLock()
		return nil, err
	}

	go e.runOperation(context.Background(), op, &req)
	return op, nil
}

// ─── Main Orchestration State Machine ─────────────────────────────────────────

func (e *engine) runOperation(ctx context.Context, op *Operation, pitrReq *pitr.PITRRequest) {
	defer e.releaseLock()

	var err error
	defer func() {
		if err != nil {
			now := time.Now().UTC()
			op.RecoveryCompletionTime = &now
			op.ActualRTOMs = now.Sub(op.RecoveryStartTime).Milliseconds()
			op.ErrorMessage = err.Error()
			if op.State != StateManualInterventionRequired {
				_ = e.transitionState(ctx, op, StateFailed, err.Error(), nil)
			}
			_ = e.persistOperation(ctx, op)
			e.logger.Error("recovery operation failed",
				slog.String("id", op.ID.String()),
				slog.String("type", string(op.RecoveryType)),
				slog.String("error", err.Error()),
			)
		}
	}()

	switch op.RecoveryType {
	case TypeOldPrimaryRejoin:
		err = e.executeOldPrimaryRejoin(ctx, op)
	case TypeReplicaRebuild:
		err = e.executeReplicaRebuild(ctx, op)
	case TypeBackupRestore, TypePITR:
		if pitrReq == nil {
			pitrReq = &pitr.PITRRequest{
				TargetTime:   op.RequestedRecoveryTimestamp,
				BackupID:     op.BackupID,
				IsolatedPort: op.IsolatedPort,
			}
		}
		err = e.executePITRWorkflow(ctx, op, *pitrReq)
	default:
		err = fmt.Errorf("unsupported recovery type: %s", op.RecoveryType)
	}
}

// ─── Part A: Old-Primary Recovery Workflow ────────────────────────────────────

func (e *engine) executeOldPrimaryRejoin(ctx context.Context, op *Operation) error {
	targetContainer := resolveContainerName(op.TargetNodeID)
	targetHost := resolveHost(op.TargetNodeID)
	currentPrimaryHost := resolveHost(op.SourcePrimaryID)

	if op.TargetNodeID == op.SourcePrimaryID {
		return fmt.Errorf("target_node_id %s is already the active authoritative primary", op.TargetNodeID)
	}

	// Step 1: VALIDATING — Keep isolated from application writes & inspect WAL/timeline divergence
	if op.State == StateRecoveryRequested {
		_ = e.transitionState(ctx, op, StateValidating,
			fmt.Sprintf("validating old primary %s and enforcing write isolation", op.TargetNodeID), nil)
		_ = e.persistOperation(ctx, op)
	}

	// Ensure container is running so we can inspect/reconfigure it, while keeping writes blocked
	_, _ = e.runWithRetry(ctx, op, "ensure container started", func() error {
		return exec.CommandContext(ctx, "docker", "start", targetContainer).Run()
	})
	time.Sleep(2 * time.Second)

	// Explicitly enforce read-only isolation on old primary before anything else (Part A req 2)
	if e.fencer != nil {
		_, _ = e.fencer.Fence(ctx, op.TargetNodeID, fencing.MethodReadOnlyDemote)
	}

	// Inspect database state & compare timeline/WAL with current primary (Part A req 3, 4, 5)
	oldTL, oldLSN, oldErr := inspectNodeWAL(ctx, targetHost)
	curTL, curLSN, curErr := inspectNodeWAL(ctx, currentPrimaryHost)
	if curErr != nil {
		return fmt.Errorf("cannot reach current primary %s: %w", currentPrimaryHost, curErr)
	}
	op.LatestRecoverableLSN = curLSN

	diverged := oldErr != nil || oldTL != curTL || oldLSN > curLSN
	op.Checkpoint["old_timeline"] = oldTL
	op.Checkpoint["old_lsn"] = oldLSN
	op.Checkpoint["current_primary_timeline"] = curTL
	op.Checkpoint["current_primary_lsn"] = curLSN
	op.Checkpoint["timeline_diverged"] = diverged

	e.logger.Info("compared old primary vs current primary WAL state",
		slog.Int("old_tl", oldTL), slog.String("old_lsn", oldLSN),
		slog.Int("cur_tl", curTL), slog.String("cur_lsn", curLSN),
		slog.Bool("diverged", diverged),
	)

	// Step 2: RESTORE_IN_PROGRESS — Perform fresh pg_basebackup from current primary when required (Part A req 8)
	_ = e.transitionState(ctx, op, StateRestoreInProgress,
		fmt.Sprintf("rebuilding %s from current primary %s via pg_basebackup (diverged=%v)", op.TargetNodeID, op.SourcePrimaryID, diverged),
		map[string]any{"old_timeline": oldTL, "current_timeline": curTL, "diverged": diverged})
	_ = e.persistOperation(ctx, op)

	if err := e.rebuildViaBaseBackup(ctx, op, targetContainer, op.TargetNodeID, currentPrimaryHost); err != nil {
		return err
	}

	// Step 3: CONSISTENCY_CHECK — Verify streaming replication + physical & logical consistency
	return e.verifyAndCompleteClusterRecovery(ctx, op, currentPrimaryHost, targetHost)
}

// ─── Replica Rebuild Workflow ─────────────────────────────────────────────────

func (e *engine) executeReplicaRebuild(ctx context.Context, op *Operation) error {
	targetContainer := resolveContainerName(op.TargetNodeID)
	targetHost := resolveHost(op.TargetNodeID)
	currentPrimaryHost := resolveHost(op.SourcePrimaryID)

	_ = e.transitionState(ctx, op, StateValidating,
		fmt.Sprintf("validating replica %s rebuild against primary %s", op.TargetNodeID, op.SourcePrimaryID), nil)
	_, curLSN, curErr := inspectNodeWAL(ctx, currentPrimaryHost)
	if curErr != nil {
		return fmt.Errorf("current primary %s unreachable: %w", currentPrimaryHost, curErr)
	}
	op.LatestRecoverableLSN = curLSN

	_ = e.transitionState(ctx, op, StateRestoreInProgress,
		fmt.Sprintf("rebuilding replica %s via pg_basebackup from %s", op.TargetNodeID, currentPrimaryHost), nil)
	_ = e.persistOperation(ctx, op)

	if err := e.rebuildViaBaseBackup(ctx, op, targetContainer, op.TargetNodeID, currentPrimaryHost); err != nil {
		return err
	}

	return e.verifyAndCompleteClusterRecovery(ctx, op, currentPrimaryHost, targetHost)
}

// rebuildViaBaseBackup safely stops target container, wipes its PGDATA, runs pg_basebackup -R, and starts it.
func (e *engine) rebuildViaBaseBackup(ctx context.Context, op *Operation, targetContainer, replicaName, primaryHost string) error {
	volumeName := resolveVolumeName(op.TargetNodeID)

	// 1. Stop the target node container (never the active primary!)
	if _, err := e.runWithRetry(ctx, op, "stop target container", func() error {
		return exec.CommandContext(ctx, "docker", "stop", "-t", "5", targetContainer).Run()
	}); err != nil {
		return fmt.Errorf("stop %s: %w", targetContainer, err)
	}

	// 2. Run pg_basebackup into the target container's volume using deploy-pgbackrest image
	_ = e.transitionState(ctx, op, StateReplicationConfiguring,
		fmt.Sprintf("running pg_basebackup and writing standby.signal for %s -> %s", replicaName, primaryHost), nil)

	// After pg_basebackup -R, overwrite postgresql.auto.conf to eliminate stale entries.
	// pg_basebackup -R appends primary_conninfo; combined with any pre-existing auto.conf
	// content this can leave orphaned primary_slot_name or wrong host entries.
	// Use echo > (overwrite) for the first line, echo >> (append) for subsequent lines.
	bbScript := fmt.Sprintf(
		"rm -rf /var/lib/postgresql/data/* /var/lib/postgresql/data/.[!.]* && "+
			"PGPASSWORD=repl_pass_secure pg_basebackup -h %s -p 5432 -U replicator -D /var/lib/postgresql/data -Fp -Xs -P -R && "+
			"echo \"primary_conninfo = 'host=%s port=5432 user=replicator password=repl_pass_secure application_name=%s sslmode=disable'\" > /var/lib/postgresql/data/postgresql.auto.conf && "+
			"echo \"default_transaction_read_only = off\" >> /var/lib/postgresql/data/postgresql.auto.conf && "+
			"echo \"synchronous_standby_names = ''\" >> /var/lib/postgresql/data/postgresql.auto.conf && "+
			"chown -R postgres:postgres /var/lib/postgresql/data && chmod 0700 /var/lib/postgresql/data",
		primaryHost, primaryHost, replicaName,
	)

	if _, err := e.runWithRetry(ctx, op, "pg_basebackup", func() error {
		cmd := exec.CommandContext(ctx, "docker", "run", "--rm",
			"--network", pitr.DefaultNetwork,
			"-v", volumeName+":/var/lib/postgresql/data",
			pitr.DefaultPostgresImage,
			"bash", "-c", bbScript,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}); err != nil {
		return fmt.Errorf("pg_basebackup failed for %s: %w", replicaName, err)
	}

	// 3. Start the reconfigured replica container
	_ = e.transitionState(ctx, op, StateDatabaseStarting,
		fmt.Sprintf("starting %s as streaming replica of %s", targetContainer, primaryHost), nil)
	if _, err := e.runWithRetry(ctx, op, "start rebuilt replica", func() error {
		return exec.CommandContext(ctx, "docker", "start", targetContainer).Run()
	}); err != nil {
		return fmt.Errorf("start %s: %w", targetContainer, err)
	}

	// 4. Wait up to 30s for streaming replication to become active
	return e.waitForReplicaStreaming(ctx, resolveHost(op.TargetNodeID), 30*time.Second)
}

func (e *engine) verifyAndCompleteClusterRecovery(ctx context.Context, op *Operation, primaryHost, replicaHost string) error {
	_ = e.transitionState(ctx, op, StateConsistencyCheck,
		fmt.Sprintf("running physical and logical consistency checks between %s and %s", primaryHost, replicaHost), nil)

	if e.verifier != nil {
		reqTables, _ := op.Checkpoint["required_tables"].([]string)
		rep, err := e.verifier.VerifyCluster(ctx, op.ClusterID, primaryHost, []string{replicaHost}, reqTables)
		op.VerificationSummary = rep
		if err != nil || (rep != nil && !rep.OverallConsistent) {
			return fmt.Errorf("consistency verification failed: %s", func() string {
				if rep != nil {
					return rep.Summary
				}
				return err.Error()
			}())
		}
	}

	// Unfence target node tracking in fencing manager (standby read-only is enforced by PostgreSQL recovery)
	if e.fencer != nil && op.RecoveryType == TypeOldPrimaryRejoin {
		stat, _ := e.fencer.IsFenced(ctx, op.TargetNodeID)
		if stat != nil && stat.IsFenced {
			// Only clear fencer status now that it is confirmed in recovery mode (pg_is_in_recovery=true)
			_, _ = e.fencer.Unfence(ctx, op.TargetNodeID)
		}
	}

	now := time.Now().UTC()
	op.RecoveryCompletionTime = &now
	op.ActualRTOMs = now.Sub(op.RecoveryStartTime).Milliseconds()
	op.VerifiedRecoveryPoint = op.LatestRecoverableLSN
	op.PotentialDataLossExposure = "zero (re-synchronized to active primary streaming)"

	_ = e.transitionState(ctx, op, StateCompleted,
		fmt.Sprintf("recovery completed in %dms; %s is streaming cleanly from %s", op.ActualRTOMs, op.TargetNodeID, primaryHost),
		map[string]any{"rto_ms": op.ActualRTOMs, "verified_lsn": op.VerifiedRecoveryPoint})
	return e.persistOperation(ctx, op)
}

// ─── Part C: PITR & Backup Restoration Workflow ───────────────────────────────

func (e *engine) executePITRWorkflow(ctx context.Context, op *Operation, req pitr.PITRRequest) error {
	_ = e.transitionState(ctx, op, StateValidating, "validating PITR target and safety policy", nil)
	_ = e.transitionState(ctx, op, StateBackupCheck, "verifying pgBackRest backup and WAL archive completeness", nil)

	points, chosen, err := e.pitrMgr.ValidateTarget(ctx, req)
	if err != nil {
		return err
	}
	op.BackupID = chosen.ID
	op.BackupAgeSeconds = int64(time.Since(chosen.CompletedAt).Seconds())
	if points != nil {
		op.LatestRecoverableLSN = chosen.StopLSN
	}

	_ = e.transitionState(ctx, op, StateRestoreInProgress,
		fmt.Sprintf("restoring pgBackRest backup %s into isolated container %s", chosen.ID, pitr.DefaultIsolatedContainer), nil)
	_ = e.transitionState(ctx, op, StateWALReplayInProgress,
		"replaying archived WAL segments up to requested target", nil)
	_ = e.persistOperation(ctx, op)

	res, err := e.pitrMgr.ExecuteIsolatedPITR(ctx, op.ClusterID, req, &op.ID)
	if res != nil {
		op.VerificationSummary = res.ConsistencyReport
		op.VerifiedRecoveryPoint = res.VerifiedRecoveryLSN
		op.PotentialDataLossExposure = res.DataLossExposure
	}
	if err != nil {
		return err
	}

	_ = e.transitionState(ctx, op, StateDatabaseStarting,
		fmt.Sprintf("isolated PITR instance started on port %d", res.IsolatedPort), nil)
	_ = e.transitionState(ctx, op, StateConsistencyCheck,
		"isolated PITR availability and table/record integrity verified", nil)

	now := time.Now().UTC()
	op.RecoveryCompletionTime = &now
	op.ActualRTOMs = now.Sub(op.RecoveryStartTime).Milliseconds()

	_ = e.transitionState(ctx, op, StateCompleted,
		fmt.Sprintf("isolated PITR completed in %dms at LSN %s (timeline %d)",
			op.ActualRTOMs, res.VerifiedRecoveryLSN, res.VerifiedTimeline),
		map[string]any{
			"rto_ms":             op.ActualRTOMs,
			"backup_id":          res.BackupUsed,
			"backup_age_seconds": op.BackupAgeSeconds,
			"verified_lsn":       res.VerifiedRecoveryLSN,
			"isolated_port":      res.IsolatedPort,
		})
	return e.persistOperation(ctx, op)
}

// ─── Helpers & Retries ────────────────────────────────────────────────────────

func (e *engine) runWithRetry(ctx context.Context, op *Operation, label string, fn func() error) (int, error) {
	maxAttempts := op.MaxRetries
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := fn(); err == nil {
			return attempt, nil
		} else {
			lastErr = err
			op.RetryCount++
			e.logger.Warn("recovery step failed, retrying with backoff",
				slog.String("step", label),
				slog.Int("attempt", attempt),
				slog.Any("error", err),
			)
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
	}
	return maxAttempts, lastErr
}

func (e *engine) waitForReplicaStreaming(ctx context.Context, host string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
	for time.Now().Before(deadline) {
		pCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, err := pgx.Connect(pCtx, connStr)
		cancel()
		if err == nil {
			var inRecov bool
			var status string
			qCtx, qCancel := context.WithTimeout(ctx, 2*time.Second)
			qErr := conn.QueryRow(qCtx, `
				SELECT pg_is_in_recovery(),
				       COALESCE((SELECT status FROM pg_stat_wal_receiver LIMIT 1), '')
			`).Scan(&inRecov, &status)
			qCancel()
			_ = conn.Close(ctx)
			if qErr == nil && inRecov && status == "streaming" {
				return nil
			}
		}
		time.Sleep(1 * time.Second)
	}
	return fmt.Errorf("node %s did not enter streaming replication within %s", host, timeout)
}

func inspectNodeWAL(ctx context.Context, host string) (timeline int, lsn string, err error) {
	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
	conn, err := pgx.Connect(pCtx, connStr)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = conn.Close(pCtx) }()

	err = conn.QueryRow(pCtx, `
		SELECT (SELECT timeline_id FROM pg_control_checkpoint()),
		       CASE WHEN pg_is_in_recovery() THEN COALESCE(pg_last_wal_replay_lsn()::text, '0/0')
		            ELSE pg_current_wal_lsn()::text END
	`).Scan(&timeline, &lsn)
	return timeline, lsn, err
}

// ─── Crash Recovery ───────────────────────────────────────────────────────────

func (e *engine) resumeInterrupted(ctx context.Context) {
	if e.coord != nil {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if e.coord.IsLeader() && e.coord.HasQuorum() {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	} else {
		time.Sleep(2 * time.Second)
	}

	events, err := e.listFromEtcd(ctx, e.clusterID)
	if err != nil {
		return
	}
	for _, op := range events {
		if !isTerminal(op.State) {
			e.logger.Warn("resuming interrupted recovery operation after controller restart",
				slog.String("id", op.ID.String()),
				slog.String("type", string(op.RecoveryType)),
				slog.String("last_state", string(op.State)),
			)
			if err := e.acquireLock(op.ID); err != nil {
				return
			}
			go e.runOperation(context.Background(), op, nil)
			return
		}
	}
}

func isTerminal(s State) bool {
	return s == StateCompleted || s == StateFailed || s == StateManualInterventionRequired
}

// ─── Persistence (PostgreSQL + etcd) ─────────────────────────────────────────

func (e *engine) transitionState(ctx context.Context, op *Operation, to State, msg string, details map[string]any) error {
	from := op.State
	op.State = to
	op.UpdatedAt = time.Now().UTC()

	tr := Transition{
		ID:             uuid.New(),
		RecoveryID:     op.ID,
		FromState:      from,
		ToState:        to,
		Message:        msg,
		Details:        details,
		TransitionedAt: op.UpdatedAt,
	}
	op.Transitions = append(op.Transitions, tr)

	e.logger.Info("recovery state transition",
		slog.String("id", op.ID.String()),
		slog.String("from", string(from)),
		slog.String("to", string(to)),
		slog.String("message", msg),
	)

	_ = e.saveToEtcd(op)

	if e.pool != nil {
		detailsJSON, _ := json.Marshal(details)
		dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = e.pool.Exec(dbCtx, `
			INSERT INTO recoverx.recovery_transitions (id, recovery_id, from_state, to_state, message, details, transitioned_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
		`, tr.ID, tr.RecoveryID, string(tr.FromState), string(tr.ToState), tr.Message, detailsJSON, tr.TransitionedAt)
		cancel()
	}
	return nil
}

func (e *engine) persistOperation(ctx context.Context, op *Operation) error {
	op.UpdatedAt = time.Now().UTC()
	_ = e.saveToEtcd(op)
	if e.pool == nil {
		return nil
	}
	cpJSON, _ := json.Marshal(op.Checkpoint)
	verJSON, _ := json.Marshal(op.VerificationSummary)
	dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := e.pool.Exec(dbCtx, `
		INSERT INTO recoverx.recovery_operations (
			id, cluster_id, recovery_type, target_node_id, source_primary_id, state,
			checkpoint, retry_count, max_retries, requested_by, approval_confirmed,
			isolated_target, isolated_port, isolated_container,
			recovery_start_time, recovery_completion_time, actual_rto_ms,
			requested_recovery_timestamp, latest_recoverable_lsn, potential_data_loss_exposure,
			verified_recovery_point, backup_id, backup_age_seconds,
			verification_summary, error_message, updated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26
		)
		ON CONFLICT (id) DO UPDATE SET
			state = EXCLUDED.state,
			checkpoint = EXCLUDED.checkpoint,
			retry_count = EXCLUDED.retry_count,
			recovery_completion_time = EXCLUDED.recovery_completion_time,
			actual_rto_ms = EXCLUDED.actual_rto_ms,
			latest_recoverable_lsn = EXCLUDED.latest_recoverable_lsn,
			potential_data_loss_exposure = EXCLUDED.potential_data_loss_exposure,
			verified_recovery_point = EXCLUDED.verified_recovery_point,
			backup_id = EXCLUDED.backup_id,
			backup_age_seconds = EXCLUDED.backup_age_seconds,
			verification_summary = EXCLUDED.verification_summary,
			error_message = EXCLUDED.error_message,
			updated_at = EXCLUDED.updated_at
	`,
		op.ID, op.ClusterID, string(op.RecoveryType), op.TargetNodeID, op.SourcePrimaryID, string(op.State),
		cpJSON, op.RetryCount, op.MaxRetries, op.RequestedBy, op.ApprovalConfirmed,
		op.IsolatedTarget, op.IsolatedPort, op.IsolatedContainer,
		op.RecoveryStartTime, op.RecoveryCompletionTime, op.ActualRTOMs,
		op.RequestedRecoveryTimestamp, op.LatestRecoverableLSN, op.PotentialDataLossExposure,
		op.VerifiedRecoveryPoint, op.BackupID, op.BackupAgeSeconds,
		verJSON, op.ErrorMessage, op.UpdatedAt,
	)
	return err
}

func (e *engine) saveToEtcd(op *Operation) error {
	if e.etcdCli == nil {
		return nil
	}
	data, err := json.Marshal(op)
	if err != nil {
		return err
	}
	eCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = e.etcdCli.Put(eCtx, fmt.Sprintf("%s%s/%s", etcdRecoveryPrefix, op.ClusterID, op.ID.String()), string(data))
	return err
}

func (e *engine) listFromEtcd(ctx context.Context, clusterID string) ([]*Operation, error) {
	if e.etcdCli == nil {
		return nil, nil
	}
	eCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	resp, err := e.etcdCli.Get(eCtx, fmt.Sprintf("%s%s/", etcdRecoveryPrefix, clusterID), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	var ops []*Operation
	for _, kv := range resp.Kvs {
		var op Operation
		if err := json.Unmarshal(kv.Value, &op); err == nil {
			ops = append(ops, &op)
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		return ops[i].RecoveryStartTime.After(ops[j].RecoveryStartTime)
	})
	return ops, nil
}

// ─── Queries ──────────────────────────────────────────────────────────────────

func (e *engine) GetRecovery(ctx context.Context, id string) (*Operation, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid uuid: %w", err)
	}
	if e.etcdCli != nil {
		eCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		resp, err := e.etcdCli.Get(eCtx, fmt.Sprintf("%s%s/%s", etcdRecoveryPrefix, e.clusterID, id))
		cancel()
		if err == nil && len(resp.Kvs) > 0 {
			var op Operation
			if json.Unmarshal(resp.Kvs[0].Value, &op) == nil {
				return &op, nil
			}
		}
	}
	return nil, ErrNotFound
}

func (e *engine) ListRecoveries(ctx context.Context, clusterID string, limit int) ([]*Operation, error) {
	if clusterID == "" {
		clusterID = e.clusterID
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	ops, err := e.listFromEtcd(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if len(ops) > limit {
		ops = ops[:limit]
	}
	return ops, nil
}

// ─── Node/Container/Volume Resolvers ──────────────────────────────────────────

func resolveContainerName(nodeID string) string {
	switch nodeID {
	case "primary-1", "primary", "postgres-primary":
		return "recoverx-postgres-primary"
	case "replica1", "postgres-replica1":
		return "recoverx-postgres-replica1"
	case "replica2", "postgres-replica2":
		return "recoverx-postgres-replica2"
	default:
		return nodeID
	}
}

func resolveHost(nodeID string) string {
	switch nodeID {
	case "primary-1", "primary", "postgres-primary":
		return "postgres-primary"
	case "replica1", "postgres-replica1":
		return "postgres-replica1"
	case "replica2", "postgres-replica2":
		return "postgres-replica2"
	default:
		return nodeID
	}
}

func resolveVolumeName(nodeID string) string {
	switch nodeID {
	case "primary-1", "primary", "postgres-primary":
		return "deploy_postgres-primary-data"
	case "replica1", "postgres-replica1":
		return "deploy_postgres-replica1-data"
	case "replica2", "postgres-replica2":
		return "deploy_postgres-replica2-data"
	default:
		return "deploy_postgres-primary-data"
	}
}
