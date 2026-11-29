package failover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/recoverx/recoverx/internal/coordination"
	"github.com/recoverx/recoverx/internal/detection"
	"github.com/recoverx/recoverx/internal/fencing"
	"github.com/recoverx/recoverx/internal/monitoring"
)

// ─── Errors ───────────────────────────────────────────────────────────────────

var (
	ErrNoLeadership       = errors.New("controller does not hold cluster leadership")
	ErrNoQuorum           = errors.New("etcd quorum not available; fail-closed")
	ErrFencingRequired    = errors.New("old primary must be fenced before promotion")
	ErrNoEligibleReplica  = errors.New("no eligible replica found; manual intervention required")
	ErrFailoverInProgress = errors.New("a failover operation is already in progress for this cluster")
	ErrNotFound           = errors.New("failover event not found")
	ErrConfirmRequired    = errors.New("manual failover requires confirm:true in request body")
	ErrAlreadyPromoted    = errors.New("replica has already been promoted; refusing to repeat promotion")
)

const (
	etcdFailoverPrefix = "/recoverx/failovers/"
	etcdPrimaryPrefix  = "/recoverx/clusters/"
)

// ─── Engine Interface ─────────────────────────────────────────────────────────

// Engine is the public interface for the Failover Engine.
type Engine interface {
	Start(ctx context.Context) error
	Stop() error

	TriggerAutomatic(ctx context.Context, oldPrimaryID string, classification string) (*Event, error)
	TriggerManual(ctx context.Context, clusterID, oldPrimaryID, targetReplicaID, reason string) (*Event, error)

	GetFailover(ctx context.Context, id string) (*Event, error)
	ListFailovers(ctx context.Context, clusterID string, limit int) ([]*Event, error)
	GetClusterPrimary(ctx context.Context, clusterID string) (*ClusterPrimary, error)
	GetTopology(ctx context.Context, clusterID string) (*TopologyResponse, error)
}

// ─── Implementation ───────────────────────────────────────────────────────────

type engine struct {
	pool          *pgxpool.Pool
	logger        *slog.Logger
	clusterID     string
	etcdEndpoints []string
	etcdCli       *clientv3.Client

	coord     coordination.Coordinator
	fencer    fencing.FencingManager
	detector  detection.Engine
	monEngine monitoring.Engine

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}

	// In-memory guard: prevents concurrent failovers & retry storms
	activeFailover  *uuid.UUID
	lastAutoAttempt map[string]time.Time
}

// NewEngine creates the Failover Engine wired to all prior-prompt subsystems.
func NewEngine(
	pool *pgxpool.Pool,
	logger *slog.Logger,
	clusterID string,
	coord coordination.Coordinator,
	fencer fencing.FencingManager,
	detector detection.Engine,
	monEngine monitoring.Engine,
	etcdEndpoints []string,
) Engine {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	var cli *clientv3.Client
	if len(etcdEndpoints) > 0 {
		cli, _ = clientv3.New(clientv3.Config{
			Endpoints:   etcdEndpoints,
			DialTimeout: 3 * time.Second,
		})
	}
	return &engine{
		pool:          pool,
		logger:        logger.With(slog.String("component", "failover_engine")),
		clusterID:     clusterID,
		etcdEndpoints: etcdEndpoints,
		etcdCli:       cli,
		coord:         coord,
		fencer:        fencer,
		detector:        detector,
		monEngine:       monEngine,
		stopCh:          make(chan struct{}),
		lastAutoAttempt: make(map[string]time.Time),
	}
}

func (e *engine) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return nil
	}
	e.running = true
	e.logger.Info("failover engine started", slog.String("cluster_id", e.clusterID))

	// Resume any INITIATED/IN_PROGRESS failover that survived a controller crash.
	go e.resumeInterrupted(ctx)

	// Watch primary health for confirmed UNAVAILABLE failure events.
	if e.detector != nil {
		go e.watchPrimaryHealth(ctx)
	}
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
	e.logger.Info("failover engine stopped")
	return nil
}

// ─── Automatic Primary Failure Watcher ────────────────────────────────────────

func (e *engine) watchPrimaryHealth(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.checkAndTriggerAutomatic(ctx)
		}
	}
}

func (e *engine) checkAndTriggerAutomatic(ctx context.Context) {
	// Skip if a failover is already running
	e.mu.Lock()
	active := e.activeFailover != nil
	e.mu.Unlock()
	if active {
		return
	}

	// Only the etcd leader may initiate automatic failover
	if e.coord != nil && (!e.coord.IsLeader() || !e.coord.HasQuorum()) {
		return
	}

	// Determine current authoritative primary
	primaryID := "primary-1"
	if cp, err := e.GetClusterPrimary(ctx, e.clusterID); err == nil && cp != nil && cp.PrimaryNodeID != "" {
		primaryID = cp.PrimaryNodeID
	}

	// Enforce cooldown per primary to avoid cascading failover retry storms
	e.mu.Lock()
	lastAttempt, seen := e.lastAutoAttempt[primaryID]
	if seen && time.Since(lastAttempt) < 60*time.Second {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()

	stateInfo, err := e.detector.GetNodeState(ctx, primaryID)
	if err != nil || stateInfo == nil {
		return
	}

	if stateInfo.CurrentState != detection.StateUnavailable || stateInfo.InMaintenance {
		return
	}

	// Validate failure classification: never failover on controller/etcd/maintenance issues
	switch stateInfo.LastFailureClassification {
	case detection.ClassMaintenance, detection.ClassControllerFailure, detection.ClassEtcdFailure:
		return
	}

	e.mu.Lock()
	e.lastAutoAttempt[primaryID] = time.Now()
	e.mu.Unlock()

	e.logger.Warn("confirmed primary failure detected; initiating automatic failover",
		slog.String("primary_id", primaryID),
		slog.String("classification", string(stateInfo.LastFailureClassification)),
		slog.Int("consecutive_failures", stateInfo.ConsecutiveFailures),
	)

	_, trigErr := e.TriggerAutomatic(ctx, primaryID, string(stateInfo.LastFailureClassification))
	if trigErr != nil && !errors.Is(trigErr, ErrFailoverInProgress) {
		e.logger.Error("automatic failover trigger failed", slog.Any("error", trigErr))
	}
}

// ─── Idempotency guard ────────────────────────────────────────────────────────

func (e *engine) acquireLock(id uuid.UUID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeFailover != nil {
		return fmt.Errorf("%w: active=%s", ErrFailoverInProgress, e.activeFailover)
	}
	e.activeFailover = &id
	return nil
}

func (e *engine) releaseLock() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.activeFailover = nil
}

// ─── Public Trigger Entry Points ──────────────────────────────────────────────

// TriggerAutomatic is invoked when primary state = UNAVAILABLE.
func (e *engine) TriggerAutomatic(ctx context.Context, oldPrimaryID, classification string) (*Event, error) {
	ev, err := e.createEvent(ctx, TriggerAutomatic, oldPrimaryID, classification, "controller")
	if err != nil {
		return nil, err
	}
	go e.runFailover(context.Background(), ev, "")
	return ev, nil
}

// TriggerManual is called by REST API for operator-driven failover.
func (e *engine) TriggerManual(ctx context.Context, clusterID, oldPrimaryID, targetReplicaID, reason string) (*Event, error) {
	ev, err := e.createEvent(ctx, TriggerManual, oldPrimaryID, "manual_request", "operator")
	if err != nil {
		return nil, err
	}
	ev.TriggerReason = reason
	if err := e.persistEvent(ctx, ev); err != nil {
		return nil, err
	}
	go e.runFailover(context.Background(), ev, targetReplicaID)
	return ev, nil
}

func (e *engine) createEvent(ctx context.Context, trigger TriggerType, oldPrimaryID, classification, initiatedBy string) (*Event, error) {
	id := uuid.New()
	if err := e.acquireLock(id); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ev := &Event{
		ID:                    id,
		ClusterID:             e.clusterID,
		State:                 StateInitiated,
		TriggerType:           trigger,
		OldPrimaryID:          oldPrimaryID,
		FailureClassification: classification,
		InitiatedBy:           initiatedBy,
		InitiatedAt:           now,
		PotentialDataLoss:     DataLossUnknown,
	}
	if err := e.persistEvent(ctx, ev); err != nil {
		e.releaseLock()
		return nil, fmt.Errorf("persist failover event: %w", err)
	}
	e.logger.Info("failover initiated",
		slog.String("id", id.String()),
		slog.String("old_primary", oldPrimaryID),
		slog.String("trigger", string(trigger)),
	)
	return ev, nil
}

// ─── Main Failover Workflow ───────────────────────────────────────────────────

func (e *engine) runFailover(ctx context.Context, ev *Event, preferredReplicaID string) {
	defer e.releaseLock()

	var err error
	defer func() {
		if err != nil {
			ev.ErrorMessage = err.Error()
			t := time.Now().UTC()
			ev.CompletedAt = &t
			ev.TotalDurationMs = t.Sub(ev.InitiatedAt).Milliseconds()
			if ev.State != StateManualInterventionRequired {
				_ = e.transitionState(ctx, ev, StateFailed, err.Error(), nil)
			}
			_ = e.persistEvent(ctx, ev)
			e.logger.Error("failover ended without promotion",
				slog.String("id", ev.ID.String()),
				slog.String("state", string(ev.State)),
				slog.String("error", err.Error()),
			)
		}
	}()

	// Resume-aware execution: skip completed phases safely.
	switch ev.State {
	case StateInitiated:
		if err = e.stepConfirmFailure(ctx, ev); err != nil {
			return
		}
		fallthrough
	case StateFailureConfirmed, StateFencingInProgress:
		if err = e.stepValidateCoordination(ctx, ev); err != nil {
			return
		}
		if err = e.stepFencePrimary(ctx, ev); err != nil {
			return
		}
		fallthrough
	case StateFencingVerified:
		if err = e.stepValidateCoordination(ctx, ev); err != nil {
			return
		}
		var selected *ReplicaCandidate
		selected, err = e.stepSelectReplica(ctx, ev, preferredReplicaID)
		if err != nil {
			return
		}
		if err = e.stepPromote(ctx, ev, selected); err != nil {
			return
		}
		if err = e.stepVerifyAndFinalize(ctx, ev, selected); err != nil {
			return
		}
	case StateReplicaSelected:
		if err = e.stepValidateCoordination(ctx, ev); err != nil {
			return
		}
		selected := &ReplicaCandidate{
			NodeID:        ev.NewPrimaryID,
			ReplayLSN:     ev.SelectedReplicaLSN,
			LagBytes:      ev.ReplicationLagBytes,
			LagDurationMs: ev.ReplicationLagMs,
		}
		if selected.NodeID == "" {
			selected, err = e.stepSelectReplica(ctx, ev, preferredReplicaID)
			if err != nil {
				return
			}
		}
		if err = e.stepPromote(ctx, ev, selected); err != nil {
			return
		}
		if err = e.stepVerifyAndFinalize(ctx, ev, selected); err != nil {
			return
		}
	case StatePromotionInProgress:
		// Crashed mid-promotion: NEVER blindly repeat pg_promote().
		// Revalidate leadership & fencing, then check if PostgreSQL already promoted.
		if err = e.stepValidateCoordination(ctx, ev); err != nil {
			return
		}
		if e.fencer != nil && !e.fencer.CanProceedWithPromotion(ctx, ev.OldPrimaryID) {
			if err = e.stepFencePrimary(ctx, ev); err != nil {
				return
			}
		}
		targetID := ev.NewPrimaryID
		if targetID == "" {
			err = fmt.Errorf("interrupted during PROMOTION_IN_PROGRESS with no target replica recorded")
			return
		}
		candidate := &ReplicaCandidate{NodeID: targetID, ReplayLSN: ev.SelectedReplicaLSN}
		if !e.checkAlreadyPromoted(ctx, targetID) {
			// Promotion did not take effect before crash; safe to issue promotion now.
			if err = e.stepPromote(ctx, ev, candidate); err != nil {
				return
			}
		} else {
			e.logger.Info("resumed failover detected replica already promoted; proceeding to verification",
				slog.String("node_id", targetID))
		}
		if err = e.stepVerifyAndFinalize(ctx, ev, candidate); err != nil {
			return
		}
	case StatePromotionVerified:
		targetID := ev.NewPrimaryID
		candidate := &ReplicaCandidate{NodeID: targetID, ReplayLSN: ev.SelectedReplicaLSN}
		if err = e.stepVerifyAndFinalize(ctx, ev, candidate); err != nil {
			return
		}
	}
}

// ─── Individual Steps ─────────────────────────────────────────────────────────

func (e *engine) stepConfirmFailure(ctx context.Context, ev *Event) error {
	// If automatic, confirm failure classification via detector
	if ev.TriggerType == TriggerAutomatic && e.detector != nil {
		result, err := e.detector.Detect(ctx, ev.OldPrimaryID)
		if err == nil && result != nil {
			if !result.SuspectedDown {
				return fmt.Errorf("failure of %s not confirmed by detection engine (node recovered)", ev.OldPrimaryID)
			}
			if result.Reason != "" {
				ev.FailureClassification = result.Reason
			}
		}
	}

	t := time.Now().UTC()
	ev.FailureConfirmedAt = &t
	_ = e.transitionState(ctx, ev, StateFailureConfirmed,
		fmt.Sprintf("failure of %s confirmed: %s", ev.OldPrimaryID, ev.FailureClassification), nil)
	return e.persistEvent(ctx, ev)
}

func (e *engine) stepValidateCoordination(ctx context.Context, ev *Event) error {
	if e.coord != nil {
		if !e.coord.IsLeader() {
			return fmt.Errorf("%w: cannot initiate failover without distributed leadership", ErrNoLeadership)
		}
		if !e.coord.HasQuorum() {
			return fmt.Errorf("%w: cannot initiate failover without etcd quorum", ErrNoQuorum)
		}
	}
	e.logger.Info("coordination validated: leader=true, quorum=true", slog.String("failover_id", ev.ID.String()))
	return nil
}

func (e *engine) stepFencePrimary(ctx context.Context, ev *Event) error {
	t := time.Now().UTC()
	ev.FencingStartedAt = &t
	_ = e.transitionState(ctx, ev, StateFencingInProgress,
		fmt.Sprintf("initiating fencing on %s", ev.OldPrimaryID), nil)
	_ = e.persistEvent(ctx, ev)

	if e.fencer != nil {
		fenceStatus, _ := e.fencer.IsFenced(ctx, ev.OldPrimaryID)
		if fenceStatus == nil || !fenceStatus.IsFenced || !fenceStatus.Verified {
			status, fenceErr := e.fencer.Fence(ctx, ev.OldPrimaryID, fencing.MethodMultiBarrier)
			if fenceErr != nil || status == nil || !status.Verified {
				details := "fencing unverified"
				if status != nil {
					details = status.VerificationDetails
				}
				return fmt.Errorf("%w: %s", ErrFencingRequired, details)
			}
		}

		if !e.fencer.CanProceedWithPromotion(ctx, ev.OldPrimaryID) {
			return fmt.Errorf("%w: CanProceedWithPromotion returned false", ErrFencingRequired)
		}
	}

	t2 := time.Now().UTC()
	ev.FencingVerifiedAt = &t2
	_ = e.transitionState(ctx, ev, StateFencingVerified,
		fmt.Sprintf("fencing of %s verified; writes blocked", ev.OldPrimaryID), nil)
	return e.persistEvent(ctx, ev)
}

func (e *engine) stepSelectReplica(ctx context.Context, ev *Event, preferredID string) (*ReplicaCandidate, error) {
	candidates, primaryLSN, err := e.collectReplicaCandidates(ctx, ev)
	if err != nil {
		return nil, fmt.Errorf("collecting replica candidates: %w", err)
	}
	ev.OldPrimaryLSN = primaryLSN

	selected := selectBestReplica(candidates, preferredID)
	if selected == nil {
		ev.Candidates = candidates
		_ = e.transitionState(ctx, ev, StateManualInterventionRequired,
			"no eligible replica found; manual intervention required", nil)
		_ = e.persistEvent(ctx, ev)
		return nil, ErrNoEligibleReplica
	}

	selected.IsSelected = true
	ev.Candidates = candidates
	ev.NewPrimaryID = selected.NodeID
	t := time.Now().UTC()
	ev.ReplicaSelectedAt = &t
	ev.SelectedReplicaLSN = selected.ReplayLSN
	ev.ReplicationLagBytes = selected.LagBytes
	ev.ReplicationLagMs = selected.LagDurationMs
	ev.PotentialDataLoss = mapDataLossEstimate(selected.DataLossRisk)

	_ = e.transitionState(ctx, ev, StateReplicaSelected,
		fmt.Sprintf("selected replica %s (score=%.1f lag=%d bytes)", selected.NodeID, selected.EligibilityScore, selected.LagBytes),
		map[string]any{
			"selected_node_id": selected.NodeID,
			"replay_lsn":       selected.ReplayLSN,
			"lag_bytes":        selected.LagBytes,
			"data_loss_risk":   string(selected.DataLossRisk),
		})
	return selected, e.persistEvent(ctx, ev)
}

func (e *engine) stepPromote(ctx context.Context, ev *Event, candidate *ReplicaCandidate) error {
	if e.checkAlreadyPromoted(ctx, candidate.NodeID) {
		e.logger.Warn("replica is already a primary; skipping promotion command",
			slog.String("node_id", candidate.NodeID))
		return ErrAlreadyPromoted
	}

	t := time.Now().UTC()
	ev.PromotionStartedAt = &t
	ev.NewPrimaryID = candidate.NodeID
	_ = e.transitionState(ctx, ev, StatePromotionInProgress,
		fmt.Sprintf("promoting replica %s to primary via pg_promote()", candidate.NodeID), nil)
	_ = e.persistEvent(ctx, ev)

	host := resolveHost(candidate.NodeID)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
	promCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(promCtx, connStr)
	if err != nil {
		return fmt.Errorf("connect to replica %s for promotion: %w", candidate.NodeID, err)
	}
	defer func() { _ = conn.Close(promCtx) }()

	var promoted bool
	if err := conn.QueryRow(promCtx, "SELECT pg_promote(wait => true, wait_seconds => 10)").Scan(&promoted); err != nil {
		return fmt.Errorf("pg_promote() failed on %s: %w", candidate.NodeID, err)
	}
	if !promoted {
		return fmt.Errorf("pg_promote() returned false on %s", candidate.NodeID)
	}

	// Clear inherited synchronous_standby_names so the newly promoted primary does not
	// block writes waiting for standbys that have not yet re-pointed to it.
	_, _ = conn.Exec(promCtx, "ALTER SYSTEM SET synchronous_standby_names = ''")
	_, _ = conn.Exec(promCtx, "SELECT pg_reload_conf()")

	e.logger.Info("pg_promote() succeeded", slog.String("node_id", candidate.NodeID))
	return nil
}

func (e *engine) stepVerifyAndFinalize(ctx context.Context, ev *Event, candidate *ReplicaCandidate) error {
	newPrimaryConn, recoveryLSN, verifyErr := e.verifyNewPrimary(ctx, candidate.NodeID, 15*time.Second)
	if verifyErr != nil {
		return fmt.Errorf("new primary %s failed write verification: %w", candidate.NodeID, verifyErr)
	}
	defer func() { _ = newPrimaryConn.Close(ctx) }()

	t := time.Now().UTC()
	ev.PromotionVerifiedAt = &t
	ev.ObservedRecoveryLSN = recoveryLSN
	ev.NewPrimaryID = candidate.NodeID

	_ = e.transitionState(ctx, ev, StatePromotionVerified,
		fmt.Sprintf("replica %s is writable as new primary (lsn=%s)", candidate.NodeID, recoveryLSN),
		map[string]any{
			"new_primary_id":        candidate.NodeID,
			"observed_recovery_lsn": recoveryLSN,
		})

	// Update cluster_primary in etcd and on the new primary
	cp := &ClusterPrimary{
		ClusterID:     ev.ClusterID,
		PrimaryNodeID: candidate.NodeID,
		PrimaryHost:   resolveHost(candidate.NodeID),
		PrimaryPort:   5432,
		PromotedAt:    t,
		FailoverID:    &ev.ID,
		UpdatedAt:     t,
	}
	_ = e.saveClusterPrimaryToEtcd(ctx, cp)
	_ = e.saveClusterPrimaryToConn(ctx, newPrimaryConn, cp)

	t2 := time.Now().UTC()
	ev.CompletedAt = &t2
	ev.TotalDurationMs = t2.Sub(ev.InitiatedAt).Milliseconds()

	_ = e.transitionState(ctx, ev, StateCompleted,
		fmt.Sprintf("failover completed in %dms; new primary=%s", ev.TotalDurationMs, candidate.NodeID),
		map[string]any{
			"duration_ms": ev.TotalDurationMs,
			"new_primary": candidate.NodeID,
			"data_loss":   string(ev.PotentialDataLoss),
		})

	_ = e.persistEvent(ctx, ev)
	// Sync full failover record, transitions, and candidates to the new primary DB
	_ = e.syncEventToConn(ctx, newPrimaryConn, ev)

	e.logger.Info("FAILOVER COMPLETED SUCCESSFULLY",
		slog.String("id", ev.ID.String()),
		slog.String("new_primary", candidate.NodeID),
		slog.Int64("duration_ms", ev.TotalDurationMs),
		slog.String("data_loss", string(ev.PotentialDataLoss)),
	)
	return nil
}

// ─── Replica Selection Algorithm ─────────────────────────────────────────────

func (e *engine) collectReplicaCandidates(ctx context.Context, ev *Event) ([]ReplicaCandidate, string, error) {
	var candidates []ReplicaCandidate
	primaryLSN := ""

	if e.detector != nil {
		report, err := e.detector.EvaluateFailoverEligibility(ctx, ev.ClusterID)
		if err == nil && report != nil {
			primaryLSN = report.PrimaryCurrentLSN
			for _, c := range report.Candidates {
				if c.NodeID == ev.OldPrimaryID {
					continue
				}
				// Re-probe live LSN/connectivity directly if monitoring had stale data
				liveLSN, liveLag, inRecov, alive := e.probeReplicaLive(ctx, c.NodeID)
				if !alive || !inRecov {
					candidates = append(candidates, ReplicaCandidate{
						ID:               uuid.New(),
						FailoverID:       ev.ID,
						NodeID:           c.NodeID,
						SyncState:        c.SyncState,
						IsStreaming:      false,
						ReplayLSN:        c.ReplayLSN,
						LagBytes:         c.LagBytes,
						LagDurationMs:    c.LagDurationMs,
						EligibilityScore: 0,
						IsEligible:       false,
						DataLossRisk:     detection.RiskIneligible,
						AssessmentReason: "replica unreachable or not in recovery",
						EvaluatedAt:      time.Now().UTC(),
					})
					continue
				}
				replayLSN := c.ReplayLSN
				if liveLSN != "" {
					replayLSN = liveLSN
				}
				lagBytes := c.LagBytes
				if liveLag >= 0 {
					lagBytes = liveLag
				}
				score, risk, eligible, reason := scoreReplica(c.SyncState, true, lagBytes)
				candidates = append(candidates, ReplicaCandidate{
					ID:               uuid.New(),
					FailoverID:       ev.ID,
					NodeID:           c.NodeID,
					SyncState:        c.SyncState,
					IsStreaming:      true,
					ReplayLSN:        replayLSN,
					LagBytes:         lagBytes,
					LagDurationMs:    c.LagDurationMs,
					EligibilityScore: score,
					IsEligible:       eligible,
					DataLossRisk:     risk,
					AssessmentReason: reason,
					EvaluatedAt:      time.Now().UTC(),
				})
			}
		}
	}

	if len(candidates) == 0 {
		candidates = e.staticTopologyCandidates(ctx, ev)
	}
	return candidates, primaryLSN, nil
}

func (e *engine) staticTopologyCandidates(ctx context.Context, ev *Event) []ReplicaCandidate {
	statics := []struct {
		nodeID    string
		syncState string
	}{
		{"replica1", "sync"},
		{"replica2", "potential"},
	}

	var candidates []ReplicaCandidate
	for _, r := range statics {
		if r.nodeID == ev.OldPrimaryID {
			continue
		}
		replayLSN, lagBytes, inRecov, alive := e.probeReplicaLive(ctx, r.nodeID)
		streaming := alive && inRecov
		score, risk, eligible, reason := scoreReplica(r.syncState, streaming, lagBytes)
		candidates = append(candidates, ReplicaCandidate{
			ID:               uuid.New(),
			FailoverID:       ev.ID,
			NodeID:           r.nodeID,
			SyncState:        r.syncState,
			IsStreaming:      streaming,
			ReplayLSN:        replayLSN,
			LagBytes:         lagBytes,
			EligibilityScore: score,
			IsEligible:       eligible,
			DataLossRisk:     risk,
			AssessmentReason: reason,
			EvaluatedAt:      time.Now().UTC(),
		})
	}
	return candidates
}

func (e *engine) probeReplicaLive(ctx context.Context, nodeID string) (lsn string, lagBytes int64, inRecovery bool, alive bool) {
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	host := resolveHost(nodeID)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
	conn, err := pgx.Connect(probeCtx, connStr)
	if err != nil {
		return "", 0, false, false
	}
	defer func() { _ = conn.Close(probeCtx) }()

	var recov bool
	var replayLSN *string
	var lagVal *int64
	err = conn.QueryRow(probeCtx, `
		SELECT pg_is_in_recovery(),
		       pg_last_wal_replay_lsn()::text,
		       COALESCE(pg_wal_lsn_diff(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn()), 0)::bigint
	`).Scan(&recov, &replayLSN, &lagVal)
	if err != nil {
		return "", 0, false, true
	}
	if replayLSN != nil {
		lsn = *replayLSN
	}
	if lagVal != nil {
		lagBytes = *lagVal
	}
	return lsn, lagBytes, recov, true
}

func selectBestReplica(candidates []ReplicaCandidate, preferredID string) *ReplicaCandidate {
	if len(candidates) == 0 {
		return nil
	}
	if preferredID != "" {
		for i := range candidates {
			if candidates[i].NodeID == preferredID && candidates[i].IsEligible {
				return &candidates[i]
			}
		}
		return nil
	}
	var best *ReplicaCandidate
	for i := range candidates {
		c := &candidates[i]
		if !c.IsEligible {
			continue
		}
		if best == nil || c.EligibilityScore > best.EligibilityScore {
			best = c
		}
	}
	return best
}

func scoreReplica(syncState string, streaming bool, lagBytes int64) (float64, detection.DataLossRisk, bool, string) {
	if !streaming {
		return 0, detection.RiskIneligible, false, "replica is not streaming or unreachable"
	}

	score := 50.0
	risk := detection.RiskPotentialDataLoss

	switch syncState {
	case "sync":
		score += 40.0
		if lagBytes == 0 {
			risk = detection.RiskZeroDataLoss
		} else {
			risk = detection.RiskMinimalDataLoss
		}
	case "potential":
		score += 20.0
		risk = detection.RiskMinimalDataLoss
	}

	if lagBytes == 0 {
		score += 10.0
	} else if lagBytes < 1024*1024 {
		score += 5.0
	} else if lagBytes > 50*1024*1024 {
		score -= 20.0
	}

	if score < 30 {
		return score, detection.RiskIneligible, false, fmt.Sprintf("score too low: %.1f (lag=%d bytes)", score, lagBytes)
	}
	return score, risk, true, fmt.Sprintf("eligible: syncState=%s streaming=true score=%.1f lag=%dB", syncState, score, lagBytes)
}

func mapDataLossEstimate(r detection.DataLossRisk) DataLossEstimate {
	switch r {
	case detection.RiskZeroDataLoss:
		return DataLossZero
	case detection.RiskMinimalDataLoss:
		return DataLossMinimal
	case detection.RiskPotentialDataLoss:
		return DataLossPotential
	default:
		return DataLossUnknown
	}
}

// ─── Verification & Metadata ──────────────────────────────────────────────────

func (e *engine) checkAlreadyPromoted(ctx context.Context, nodeID string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	host := resolveHost(nodeID)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
	conn, err := pgx.Connect(probeCtx, connStr)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close(probeCtx) }()
	var inRecovery bool
	if err := conn.QueryRow(probeCtx, "SELECT pg_is_in_recovery()").Scan(&inRecovery); err != nil {
		return false
	}
	return !inRecovery
}

func (e *engine) verifyNewPrimary(ctx context.Context, nodeID string, maxWait time.Duration) (*pgx.Conn, string, error) {
	deadline := time.Now().Add(maxWait)
	host := resolveHost(nodeID)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)

	for time.Now().Before(deadline) {
		probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, err := pgx.Connect(probeCtx, connStr)
		cancel()
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}

		var inRecovery bool
		probeCtx2, cancel2 := context.WithTimeout(ctx, 2*time.Second)
		scanErr := conn.QueryRow(probeCtx2, "SELECT pg_is_in_recovery()").Scan(&inRecovery)
		cancel2()
		if scanErr != nil || inRecovery {
			_ = conn.Close(ctx)
			time.Sleep(500 * time.Millisecond)
			continue
		}

		var lsn string
		probeCtx3, cancel3 := context.WithTimeout(ctx, 3*time.Second)
		writeErr := conn.QueryRow(probeCtx3, `
			INSERT INTO fencing_probe (id, probe_payload)
			VALUES (998, 'failover_verification')
			ON CONFLICT (id) DO UPDATE SET probed_at = CURRENT_TIMESTAMP
			RETURNING pg_current_wal_lsn()::text
		`).Scan(&lsn)
		cancel3()
		if writeErr == nil {
			e.logger.Info("new primary write verification passed",
				slog.String("node_id", nodeID),
				slog.String("lsn", lsn),
			)
			return conn, lsn, nil
		}
		_ = conn.Close(ctx)
		time.Sleep(500 * time.Millisecond)
	}
	return nil, "", fmt.Errorf("new primary %s did not become writable within %s", nodeID, maxWait)
}

// ─── Crash Recovery ───────────────────────────────────────────────────────────

func (e *engine) resumeInterrupted(ctx context.Context) {
	// Wait up to 10s for coordinator to acquire etcd leadership and quorum after restart.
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

	var interrupted *Event
	// 1. Check etcd first (most up-to-date even when old primary was down)
	if events, err := e.listFromEtcd(ctx, e.clusterID); err == nil {
		for _, ev := range events {
			if !isTerminalState(ev.State) {
				interrupted = ev
				break
			}
		}
	}

	// 2. Fallback to PostgreSQL if nothing found in etcd
	if interrupted == nil && e.pool != nil {
		var uid uuid.UUID
		err := e.pool.QueryRow(ctx, `
			SELECT id FROM failover_events
			WHERE state NOT IN ('COMPLETED','FAILED','MANUAL_INTERVENTION_REQUIRED')
			  AND cluster_id = $1
			ORDER BY initiated_at ASC LIMIT 1
		`, e.clusterID).Scan(&uid)
		if err == nil {
			interrupted, _ = e.scanEvent(ctx, uid)
		}
	}

	if interrupted == nil {
		return
	}

	e.logger.Warn("resuming interrupted failover after controller restart",
		slog.String("id", interrupted.ID.String()),
		slog.String("last_state", string(interrupted.State)),
	)

	if e.coord != nil && (!e.coord.IsLeader() || !e.coord.HasQuorum()) {
		_ = e.transitionState(ctx, interrupted, StateFailed,
			"controller restarted without leadership/quorum; cannot safely resume", nil)
		interrupted.ErrorMessage = "leadership or quorum lost during restart"
		_ = e.persistEvent(ctx, interrupted)
		return
	}

	if err := e.acquireLock(interrupted.ID); err != nil {
		return
	}
	go e.runFailover(context.Background(), interrupted, "")
}

func isTerminalState(s State) bool {
	return s == StateCompleted || s == StateFailed || s == StateManualInterventionRequired
}

// ─── Persistence (PostgreSQL + etcd) ─────────────────────────────────────────

func (e *engine) transitionState(ctx context.Context, ev *Event, newState State, message string, details map[string]any) error {
	fromState := ev.State
	ev.State = newState
	e.logger.Info("failover state transition",
		slog.String("id", ev.ID.String()),
		slog.String("from", string(fromState)),
		slog.String("to", string(newState)),
		slog.String("message", message),
	)

	tr := Transition{
		ID:             uuid.New(),
		FailoverID:     ev.ID,
		FromState:      fromState,
		ToState:        newState,
		Message:        message,
		Details:        details,
		TransitionedAt: time.Now().UTC(),
	}
	ev.Transitions = append(ev.Transitions, tr)

	_ = e.saveEventToEtcd(ctx, ev)

	if e.pool != nil {
		detailsJSON, _ := json.Marshal(details)
		dbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = e.pool.Exec(dbCtx, `
			INSERT INTO failover_transitions (id, failover_id, from_state, to_state, message, details, transitioned_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, tr.ID, tr.FailoverID, string(tr.FromState), string(tr.ToState), tr.Message, detailsJSON, tr.TransitionedAt)
		cancel()
	}
	return nil
}

func (e *engine) persistEvent(ctx context.Context, ev *Event) error {
	_ = e.saveEventToEtcd(ctx, ev)
	if e.pool == nil {
		return nil
	}
	dbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = e.upsertEventDB(dbCtx, e.pool, ev)
	return nil
}

func (e *engine) saveEventToEtcd(ctx context.Context, ev *Event) error {
	if e.etcdCli == nil {
		return nil
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	eCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	key := fmt.Sprintf("%s%s/%s", etcdFailoverPrefix, ev.ClusterID, ev.ID.String())
	_, err = e.etcdCli.Put(eCtx, key, string(data))
	return err
}

func (e *engine) listFromEtcd(ctx context.Context, clusterID string) ([]*Event, error) {
	if e.etcdCli == nil {
		return nil, nil
	}
	if clusterID == "" {
		clusterID = e.clusterID
	}
	eCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("%s%s/", etcdFailoverPrefix, clusterID)
	resp, err := e.etcdCli.Get(eCtx, prefix, clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	var events []*Event
	for _, kv := range resp.Kvs {
		var ev Event
		if err := json.Unmarshal(kv.Value, &ev); err == nil {
			events = append(events, &ev)
		}
	}
	sort.Slice(events, func(i, j int) bool {
		return events[i].InitiatedAt.After(events[j].InitiatedAt)
	})
	return events, nil
}

func (e *engine) getFromEtcd(ctx context.Context, clusterID, id string) (*Event, error) {
	if e.etcdCli == nil {
		return nil, ErrNotFound
	}
	if clusterID == "" {
		clusterID = e.clusterID
	}
	eCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	key := fmt.Sprintf("%s%s/%s", etcdFailoverPrefix, clusterID, id)
	resp, err := e.etcdCli.Get(eCtx, key)
	if err != nil || len(resp.Kvs) == 0 {
		return nil, ErrNotFound
	}
	var ev Event
	if err := json.Unmarshal(resp.Kvs[0].Value, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

func (e *engine) saveClusterPrimaryToEtcd(ctx context.Context, cp *ClusterPrimary) error {
	if e.etcdCli == nil {
		return nil
	}
	data, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	eCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	key := fmt.Sprintf("%s%s/primary", etcdPrimaryPrefix, cp.ClusterID)
	_, err = e.etcdCli.Put(eCtx, key, string(data))
	return err
}

func (e *engine) getClusterPrimaryFromEtcd(ctx context.Context, clusterID string) (*ClusterPrimary, error) {
	if e.etcdCli == nil {
		return nil, ErrNotFound
	}
	eCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	key := fmt.Sprintf("%s%s/primary", etcdPrimaryPrefix, clusterID)
	resp, err := e.etcdCli.Get(eCtx, key)
	if err != nil || len(resp.Kvs) == 0 {
		return nil, ErrNotFound
	}
	var cp ClusterPrimary
	if err := json.Unmarshal(resp.Kvs[0].Value, &cp); err != nil {
		return nil, err
	}
	return &cp, nil
}

type dbExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (any, error)
}

func (e *engine) upsertEventDB(ctx context.Context, pool *pgxpool.Pool, ev *Event) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO failover_events (
			id, cluster_id, state, trigger_type, trigger_reason, old_primary_id, new_primary_id,
			failure_classification, initiated_by, initiated_at,
			failure_confirmed_at, fencing_started_at, fencing_verified_at,
			replica_selected_at, promotion_started_at, promotion_verified_at, completed_at,
			old_primary_lsn, selected_replica_lsn, replication_lag_bytes, replication_lag_ms,
			potential_data_loss, observed_recovery_lsn, total_duration_ms, error_message
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,
			$11,$12,$13,$14,$15,$16,$17,
			$18,$19,$20,$21,$22,$23,$24,$25
		)
		ON CONFLICT (id) DO UPDATE SET
			state                  = EXCLUDED.state,
			new_primary_id         = EXCLUDED.new_primary_id,
			failure_confirmed_at   = EXCLUDED.failure_confirmed_at,
			fencing_started_at     = EXCLUDED.fencing_started_at,
			fencing_verified_at    = EXCLUDED.fencing_verified_at,
			replica_selected_at    = EXCLUDED.replica_selected_at,
			promotion_started_at   = EXCLUDED.promotion_started_at,
			promotion_verified_at  = EXCLUDED.promotion_verified_at,
			completed_at           = EXCLUDED.completed_at,
			old_primary_lsn        = EXCLUDED.old_primary_lsn,
			selected_replica_lsn   = EXCLUDED.selected_replica_lsn,
			replication_lag_bytes  = EXCLUDED.replication_lag_bytes,
			replication_lag_ms     = EXCLUDED.replication_lag_ms,
			potential_data_loss    = EXCLUDED.potential_data_loss,
			observed_recovery_lsn  = EXCLUDED.observed_recovery_lsn,
			total_duration_ms      = EXCLUDED.total_duration_ms,
			error_message          = EXCLUDED.error_message
	`,
		ev.ID, ev.ClusterID, string(ev.State), string(ev.TriggerType),
		ev.TriggerReason, ev.OldPrimaryID, nullableStr(ev.NewPrimaryID),
		ev.FailureClassification, ev.InitiatedBy, ev.InitiatedAt,
		ev.FailureConfirmedAt, ev.FencingStartedAt, ev.FencingVerifiedAt,
		ev.ReplicaSelectedAt, ev.PromotionStartedAt, ev.PromotionVerifiedAt, ev.CompletedAt,
		nullableStr(ev.OldPrimaryLSN), nullableStr(ev.SelectedReplicaLSN),
		ev.ReplicationLagBytes, ev.ReplicationLagMs,
		string(ev.PotentialDataLoss), nullableStr(ev.ObservedRecoveryLSN),
		ev.TotalDurationMs, nullableStr(ev.ErrorMessage),
	)
	return err
}

func (e *engine) saveClusterPrimaryToConn(ctx context.Context, conn *pgx.Conn, cp *ClusterPrimary) error {
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := conn.Exec(dbCtx, `
		INSERT INTO cluster_primary (cluster_id, primary_node_id, primary_host, primary_port, promoted_at, failover_id, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (cluster_id) DO UPDATE SET
			primary_node_id = EXCLUDED.primary_node_id,
			primary_host    = EXCLUDED.primary_host,
			promoted_at     = EXCLUDED.promoted_at,
			failover_id     = EXCLUDED.failover_id,
			updated_at      = EXCLUDED.updated_at
	`, cp.ClusterID, cp.PrimaryNodeID, cp.PrimaryHost, cp.PrimaryPort, cp.PromotedAt, cp.FailoverID, cp.UpdatedAt)
	return err
}

func (e *engine) syncEventToConn(ctx context.Context, conn *pgx.Conn, ev *Event) error {
	dbCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := conn.Exec(dbCtx, `
		INSERT INTO failover_events (
			id, cluster_id, state, trigger_type, trigger_reason, old_primary_id, new_primary_id,
			failure_classification, initiated_by, initiated_at,
			failure_confirmed_at, fencing_started_at, fencing_verified_at,
			replica_selected_at, promotion_started_at, promotion_verified_at, completed_at,
			old_primary_lsn, selected_replica_lsn, replication_lag_bytes, replication_lag_ms,
			potential_data_loss, observed_recovery_lsn, total_duration_ms, error_message
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,
			$11,$12,$13,$14,$15,$16,$17,
			$18,$19,$20,$21,$22,$23,$24,$25
		)
		ON CONFLICT (id) DO UPDATE SET
			state = EXCLUDED.state, new_primary_id = EXCLUDED.new_primary_id,
			completed_at = EXCLUDED.completed_at, observed_recovery_lsn = EXCLUDED.observed_recovery_lsn,
			total_duration_ms = EXCLUDED.total_duration_ms
	`,
		ev.ID, ev.ClusterID, string(ev.State), string(ev.TriggerType),
		ev.TriggerReason, ev.OldPrimaryID, nullableStr(ev.NewPrimaryID),
		ev.FailureClassification, ev.InitiatedBy, ev.InitiatedAt,
		ev.FailureConfirmedAt, ev.FencingStartedAt, ev.FencingVerifiedAt,
		ev.ReplicaSelectedAt, ev.PromotionStartedAt, ev.PromotionVerifiedAt, ev.CompletedAt,
		nullableStr(ev.OldPrimaryLSN), nullableStr(ev.SelectedReplicaLSN),
		ev.ReplicationLagBytes, ev.ReplicationLagMs,
		string(ev.PotentialDataLoss), nullableStr(ev.ObservedRecoveryLSN),
		ev.TotalDurationMs, nullableStr(ev.ErrorMessage),
	)
	if err != nil {
		return err
	}

	for _, tr := range ev.Transitions {
		detailsJSON, _ := json.Marshal(tr.Details)
		_, _ = conn.Exec(dbCtx, `
			INSERT INTO failover_transitions (id, failover_id, from_state, to_state, message, details, transitioned_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING
		`, tr.ID, tr.FailoverID, string(tr.FromState), string(tr.ToState), tr.Message, detailsJSON, tr.TransitionedAt)
	}

	for _, c := range ev.Candidates {
		_, _ = conn.Exec(dbCtx, `
			INSERT INTO failover_replica_candidates (
				id, failover_id, node_id, sync_state, is_streaming, replay_lsn,
				lag_bytes, lag_duration_ms, eligibility_score, is_eligible, is_selected,
				data_loss_risk, assessment_reason, evaluated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING
		`, c.ID, ev.ID, c.NodeID, c.SyncState, c.IsStreaming, nullableStr(c.ReplayLSN),
			c.LagBytes, c.LagDurationMs, c.EligibilityScore, c.IsEligible, c.IsSelected,
			string(c.DataLossRisk), c.AssessmentReason, c.EvaluatedAt)
	}
	return nil
}

// ─── Query Methods ────────────────────────────────────────────────────────────

func (e *engine) GetFailover(ctx context.Context, id string) (*Event, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid uuid: %w", err)
	}
	// Prefer etcd (always available even during primary outage)
	if ev, err := e.getFromEtcd(ctx, e.clusterID, id); err == nil && ev != nil {
		return ev, nil
	}
	if e.pool != nil {
		uid, _ := uuid.Parse(id)
		if ev, err := e.scanEvent(ctx, uid); err == nil {
			ev.Transitions, _ = e.loadTransitions(ctx, uid)
			ev.Candidates, _ = e.loadCandidates(ctx, uid)
			return ev, nil
		}
	}
	return nil, ErrNotFound
}

func (e *engine) ListFailovers(ctx context.Context, clusterID string, limit int) ([]*Event, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if clusterID == "" {
		clusterID = e.clusterID
	}
	if events, err := e.listFromEtcd(ctx, clusterID); err == nil && len(events) > 0 {
		if len(events) > limit {
			events = events[:limit]
		}
		return events, nil
	}
	if e.pool == nil {
		return nil, nil
	}
	rows, err := e.pool.Query(ctx, `
		SELECT id FROM failover_events
		WHERE cluster_id = $1
		ORDER BY initiated_at DESC LIMIT $2
	`, clusterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []*Event
	for rows.Next() {
		var uid uuid.UUID
		if err := rows.Scan(&uid); err != nil {
			continue
		}
		ev, err := e.scanEvent(ctx, uid)
		if err == nil {
			events = append(events, ev)
		}
	}
	return events, nil
}

func (e *engine) GetClusterPrimary(ctx context.Context, clusterID string) (*ClusterPrimary, error) {
	if clusterID == "" {
		clusterID = e.clusterID
	}
	if cp, err := e.getClusterPrimaryFromEtcd(ctx, clusterID); err == nil && cp != nil {
		return cp, nil
	}
	if e.pool != nil {
		var cp ClusterPrimary
		var fid *uuid.UUID
		err := e.pool.QueryRow(ctx, `
			SELECT cluster_id, primary_node_id, primary_host, primary_port, promoted_at, failover_id, updated_at
			FROM cluster_primary WHERE cluster_id = $1
		`, clusterID).Scan(&cp.ClusterID, &cp.PrimaryNodeID, &cp.PrimaryHost, &cp.PrimaryPort,
			&cp.PromotedAt, &fid, &cp.UpdatedAt)
		if err == nil {
			cp.FailoverID = fid
			return &cp, nil
		}
	}
	return &ClusterPrimary{
		ClusterID:     clusterID,
		PrimaryNodeID: "primary-1",
		PrimaryHost:   "postgres-primary",
		PrimaryPort:   5432,
		UpdatedAt:     time.Now().UTC(),
	}, nil
}

func (e *engine) GetTopology(ctx context.Context, clusterID string) (*TopologyResponse, error) {
	cp, _ := e.GetClusterPrimary(ctx, clusterID)
	primaryState := "HEALTHY"
	if e.detector != nil {
		if st, err := e.detector.GetNodeState(ctx, cp.PrimaryNodeID); err == nil && st != nil {
			primaryState = string(st.CurrentState)
		}
	}

	primary := &NodeInfo{
		NodeID: cp.PrimaryNodeID,
		Host:   cp.PrimaryHost,
		Port:   cp.PrimaryPort,
		Role:   "primary",
		State:  primaryState,
	}

	knownNodes := []struct {
		id        string
		syncState string
	}{
		{"primary-1", ""},
		{"replica1", "sync"},
		{"replica2", "potential"},
	}

	var replicas []*NodeInfo
	for _, n := range knownNodes {
		if n.id == cp.PrimaryNodeID {
			continue
		}
		state := "UNKNOWN"
		if e.detector != nil {
			if st, err := e.detector.GetNodeState(ctx, n.id); err == nil && st != nil {
				state = string(st.CurrentState)
			}
		}
		replicas = append(replicas, &NodeInfo{
			NodeID:    n.id,
			Host:      resolveHost(n.id),
			Port:      5432,
			Role:      "replica",
			State:     state,
			SyncState: n.syncState,
		})
	}

	return &TopologyResponse{
		ClusterID: clusterID,
		Primary:   primary,
		Replicas:  replicas,
		UpdatedAt: time.Now().UTC(),
	}, nil
}

// ─── Scan Helpers ─────────────────────────────────────────────────────────────

func (e *engine) scanEvent(ctx context.Context, uid uuid.UUID) (*Event, error) {
	var ev Event
	var stateStr, trigStr, dlStr string
	var newPrimary, trigReason, failClass, oldLSN, selLSN, recovLSN, errMsg *string

	err := e.pool.QueryRow(ctx, `
		SELECT id, cluster_id, state, trigger_type, trigger_reason, old_primary_id, new_primary_id,
		       failure_classification, initiated_by, initiated_at,
		       failure_confirmed_at, fencing_started_at, fencing_verified_at,
		       replica_selected_at, promotion_started_at, promotion_verified_at, completed_at,
		       old_primary_lsn, selected_replica_lsn, replication_lag_bytes, replication_lag_ms,
		       potential_data_loss, observed_recovery_lsn, total_duration_ms, error_message
		FROM failover_events WHERE id = $1
	`, uid).Scan(
		&ev.ID, &ev.ClusterID, &stateStr, &trigStr, &trigReason,
		&ev.OldPrimaryID, &newPrimary, &failClass, &ev.InitiatedBy, &ev.InitiatedAt,
		&ev.FailureConfirmedAt, &ev.FencingStartedAt, &ev.FencingVerifiedAt,
		&ev.ReplicaSelectedAt, &ev.PromotionStartedAt, &ev.PromotionVerifiedAt, &ev.CompletedAt,
		&oldLSN, &selLSN, &ev.ReplicationLagBytes, &ev.ReplicationLagMs,
		&dlStr, &recovLSN, &ev.TotalDurationMs, &errMsg,
	)
	if err != nil {
		return nil, err
	}
	ev.State = State(stateStr)
	ev.TriggerType = TriggerType(trigStr)
	ev.PotentialDataLoss = DataLossEstimate(dlStr)
	if newPrimary != nil {
		ev.NewPrimaryID = *newPrimary
	}
	if trigReason != nil {
		ev.TriggerReason = *trigReason
	}
	if failClass != nil {
		ev.FailureClassification = *failClass
	}
	if oldLSN != nil {
		ev.OldPrimaryLSN = *oldLSN
	}
	if selLSN != nil {
		ev.SelectedReplicaLSN = *selLSN
	}
	if recovLSN != nil {
		ev.ObservedRecoveryLSN = *recovLSN
	}
	if errMsg != nil {
		ev.ErrorMessage = *errMsg
	}
	return &ev, nil
}

func (e *engine) loadTransitions(ctx context.Context, failoverID uuid.UUID) ([]Transition, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT id, failover_id, from_state, to_state, message, details, transitioned_at
		FROM failover_transitions WHERE failover_id = $1 ORDER BY transitioned_at ASC
	`, failoverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var transitions []Transition
	for rows.Next() {
		var t Transition
		var from, to string
		var details []byte
		if err := rows.Scan(&t.ID, &t.FailoverID, &from, &to, &t.Message, &details, &t.TransitionedAt); err != nil {
			continue
		}
		t.FromState = State(from)
		t.ToState = State(to)
		_ = json.Unmarshal(details, &t.Details)
		transitions = append(transitions, t)
	}
	return transitions, nil
}

func (e *engine) loadCandidates(ctx context.Context, failoverID uuid.UUID) ([]ReplicaCandidate, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT id, failover_id, node_id, sync_state, is_streaming, replay_lsn,
		       lag_bytes, lag_duration_ms, eligibility_score, is_eligible, is_selected,
		       data_loss_risk, assessment_reason, evaluated_at
		FROM failover_replica_candidates WHERE failover_id = $1 ORDER BY eligibility_score DESC
	`, failoverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []ReplicaCandidate
	for rows.Next() {
		var c ReplicaCandidate
		var dlRisk string
		if err := rows.Scan(&c.ID, &c.FailoverID, &c.NodeID, &c.SyncState, &c.IsStreaming,
			&c.ReplayLSN, &c.LagBytes, &c.LagDurationMs, &c.EligibilityScore, &c.IsEligible,
			&c.IsSelected, &dlRisk, &c.AssessmentReason, &c.EvaluatedAt); err != nil {
			continue
		}
		c.DataLossRisk = detection.DataLossRisk(dlRisk)
		candidates = append(candidates, c)
	}
	return candidates, nil
}

// ─── Utilities ────────────────────────────────────────────────────────────────

func resolveHost(nodeID string) string {
	switch nodeID {
	case "replica1", "postgres-replica1":
		return "postgres-replica1"
	case "replica2", "postgres-replica2":
		return "postgres-replica2"
	case "primary-1", "primary", "postgres-primary":
		return "postgres-primary"
	default:
		return nodeID
	}
}

func nullableStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
