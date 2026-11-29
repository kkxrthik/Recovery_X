package detection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/recoverx/recoverx/internal/cluster"
	"github.com/recoverx/recoverx/internal/monitoring"
)

var (
	ErrNodeNotFound  = errors.New("cluster node not found")
	ErrEventNotFound = errors.New("failure event not found")
)

// Engine defines the operational interface for the Failure Detection Engine.
type Engine interface {
	Start(ctx context.Context) error
	Stop() error
	GetNodeState(ctx context.Context, nodeID string) (*NodeStateInfo, error)
	GetClusterFailures(ctx context.Context, clusterID string) (*ClusterFailuresSummary, error)
	GetEvents(ctx context.Context, filter EventFilter) ([]*FailureEvent, error)
	GetEventByID(ctx context.Context, id string) (*FailureEvent, error)
	SetMaintenance(ctx context.Context, nodeID string, enabled bool, reason string) (*NodeStateInfo, error)
	EvaluateFailoverEligibility(ctx context.Context, clusterID string) (*FailoverEligibilityReport, error)
	Detect(ctx context.Context, nodeID string) (*DetectionResult, error)
}

type engine struct {
	pool          *pgxpool.Pool
	logger        *slog.Logger
	cfg           Config
	clusterMgr    cluster.ClusterManager
	monEngine     monitoring.Engine
	classifier    *Classifier
	evaluator     *Evaluator
	etcdEndpoints []string

	mu            sync.RWMutex
	stateMachines map[string]*StateMachine
	recentEvents  []*FailureEvent
	stopCh        chan struct{}
	running       bool
}

// NewEngine creates and initializes the complete Failure Detection Engine.
func NewEngine(
	pool *pgxpool.Pool,
	logger *slog.Logger,
	clusterMgr cluster.ClusterManager,
	monEngine monitoring.Engine,
	cfg *Config,
	etcdEndpoints []string,
) Engine {
	c := DefaultConfig()
	if cfg != nil {
		c = *cfg
	}

	return &engine{
		pool:          pool,
		logger:        logger.With(slog.String("component", "failure_detector")),
		cfg:           c,
		clusterMgr:    clusterMgr,
		monEngine:     monEngine,
		classifier:    NewClassifier(),
		evaluator:     NewEvaluator(),
		etcdEndpoints: etcdEndpoints,
		stateMachines: make(map[string]*StateMachine),
		recentEvents:  make([]*FailureEvent, 0, 100),
		stopCh:        make(chan struct{}),
	}
}

// Start initiates periodic background failure detection polling.
func (e *engine) Start(ctx context.Context) error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return nil
	}
	e.running = true
	e.mu.Unlock()

	e.logger.Info("starting failure detection engine",
		slog.String("cluster_id", e.cfg.ClusterID),
		slog.Duration("check_interval", e.cfg.CheckInterval),
		slog.Duration("check_timeout", e.cfg.CheckTimeout),
		slog.Int("suspect_threshold", e.cfg.SuspectThreshold),
		slog.Int("unavailable_threshold", e.cfg.UnavailableThreshold),
	)

	// Run initial discovery & probe
	e.pollAll(ctx)

	go e.runLoop(ctx)
	return nil
}

// Stop shuts down the periodic failure detection loop.
func (e *engine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		return nil
	}
	close(e.stopCh)
	e.running = false
	e.logger.Info("failure detection engine stopped")
	return nil
}

func (e *engine) runLoop(ctx context.Context) {
	ticker := time.NewTicker(e.cfg.CheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.pollAll(ctx)
		}
	}
}

// TargetProbe represents a node target to be evaluated during a check cycle.
type TargetProbe struct {
	ID        string
	Role      string
	Host      string
	Port      int
	SyncState string
	Streaming bool
}

func (e *engine) pollAll(ctx context.Context) {
	targets := e.discoverTargets(ctx)
	if len(targets) == 0 {
		return
	}

	// Check etcd health
	etcdHealthy := e.checkEtcdHealth(ctx)

	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func(t TargetProbe) {
			defer wg.Done()
			e.probeTarget(ctx, t, etcdHealthy)
		}(target)
	}
	wg.Wait()
}

func (e *engine) discoverTargets(ctx context.Context) []TargetProbe {
	var targets []TargetProbe

	if e.clusterMgr != nil {
		nodes, err := e.clusterMgr.GetNodes(ctx)
		if err == nil && len(nodes) > 0 {
			for _, n := range nodes {
				targets = append(targets, TargetProbe{
					ID:        n.ID,
					Role:      string(n.Role),
					Host:      n.Host,
					Port:      n.Port,
					SyncState: n.SyncState,
					Streaming: n.Status == "healthy" || n.Status == "streaming",
				})
			}
		}
	}

	if len(targets) == 0 {
		targets = []TargetProbe{
			{ID: "primary-1", Role: "primary", Host: "postgres-primary", Port: 5432, Streaming: true},
			{ID: "replica1", Role: "replica", Host: "postgres-replica1", Port: 5432, SyncState: "sync", Streaming: true},
			{ID: "replica2", Role: "replica", Host: "postgres-replica2", Port: 5432, SyncState: "potential", Streaming: true},
		}
	}

	return targets
}

func (e *engine) getOrCreateStateMachine(target TargetProbe) *StateMachine {
	e.mu.Lock()
	defer e.mu.Unlock()

	sm, exists := e.stateMachines[target.ID]
	if !exists {
		sm = NewStateMachine(target.ID, e.cfg.ClusterID, target.Role, e.cfg)
		e.stateMachines[target.ID] = sm
	} else {
		sm.SetRole(target.Role)
	}
	return sm
}

func (e *engine) probeTarget(ctx context.Context, target TargetProbe, etcdHealthy bool) {
	sm := e.getOrCreateStateMachine(target)
	currentInfo := sm.Info()

	// If node is explicitly in maintenance, skip live probing
	if currentInfo.InMaintenance {
		outcome := sm.ProcessCheck(true, ClassMaintenance, "node in maintenance", 0.0)
		e.handleOutcome(ctx, outcome)
		return
	}

	// Probe the node directly
	start := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, e.cfg.CheckTimeout)
	defer cancel()

	var isHealthy bool
	var probeErr error
	var latency time.Duration

	if target.Role == "primary" {
		// Probe primary database using local pool ping
		if e.pool != nil {
			var inRecovery bool
			err := e.pool.QueryRow(probeCtx, "SELECT pg_is_in_recovery();").Scan(&inRecovery)
			latency = time.Since(start)
			if err != nil {
				probeErr = err
				isHealthy = false
			} else if inRecovery {
				probeErr = errors.New("primary node unexpectedly returned pg_is_in_recovery=true")
				isHealthy = false
			} else {
				isHealthy = true
			}
		} else {
			probeErr = errors.New("local controller pool unavailable")
			isHealthy = false
			latency = time.Since(start)
		}
	} else {
		// Probe replica:
		// 1. Check replication stream via primary views if available
		// 2. Perform direct TCP dial check to target host:port
		host := target.Host
		if host == "" || host == "127.0.0.1" {
			host = target.ID
		}
		// Clean CIDR notation if host is like "172.18.0.12/32"
		if idx := len(host) - 3; idx > 0 && host[idx:] == "/32" {
			host = host[:idx]
		}

		dialer := net.Dialer{Timeout: e.cfg.CheckTimeout}
		targetAddr := fmt.Sprintf("%s:%d", host, target.Port)
		conn, err := dialer.DialContext(probeCtx, "tcp", targetAddr)
		latency = time.Since(start)

		if err != nil {
			probeErr = err
			isHealthy = false
		} else {
			_ = conn.Close()
			isHealthy = true
		}
	}

	latencyMs := float64(latency.Microseconds()) / 1000.0

	var classification FailureClassification = ClassNone
	var reason string

	if !isHealthy {
		reason = probeErr.Error()
		classification = e.classifier.Classify(probeCtx, ClassifyParams{
			NodeID:              target.ID,
			Host:                target.Host,
			Port:                target.Port,
			Role:                target.Role,
			InMaintenance:       currentInfo.InMaintenance,
			ConsecutiveFailures: currentInfo.ConsecutiveFailures + 1,
			Latency:             latency,
			ProbeTimeout:        e.cfg.CheckTimeout,
			Err:                 probeErr,
			EtcdUnreachable:     !etcdHealthy,
			ReplicationActive:   target.Streaming,
		})
	}

	outcome := sm.ProcessCheck(isHealthy, classification, reason, latencyMs)
	e.handleOutcome(ctx, outcome)
}

func (e *engine) handleOutcome(ctx context.Context, outcome CheckOutcome) {
	if outcome.Event != nil {
		e.mu.Lock()
		e.recentEvents = append(e.recentEvents, outcome.Event)
		if len(e.recentEvents) > 500 {
			e.recentEvents = e.recentEvents[len(e.recentEvents)-500:]
		}
		e.mu.Unlock()

		e.logger.Info("failure detector event generated",
			slog.String("event_type", string(outcome.Event.EventType)),
			slog.String("node_id", outcome.Event.NodeID),
			slog.String("severity", string(outcome.Event.Severity)),
			slog.String("classification", string(outcome.Event.Classification)),
			slog.String("from_state", string(outcome.Event.FromState)),
			slog.String("to_state", string(outcome.Event.ToState)),
			slog.String("message", outcome.Event.Message),
		)

		// Persist event to failure_events table
		e.persistEvent(ctx, outcome.Event)
	}

	// Persist current state to node_states table
	e.persistState(ctx, outcome.CurrentInfo)
}

func (e *engine) checkEtcdHealth(ctx context.Context) bool {
	if len(e.etcdEndpoints) == 0 {
		return true // Assumed healthy if no etcd configured
	}
	// Try dialing first available etcd endpoint
	for _, ep := range e.etcdEndpoints {
		hostPort := ep
		if len(hostPort) > 7 && hostPort[:7] == "http://" {
			hostPort = hostPort[7:]
		}
		d := net.Dialer{Timeout: 1 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", hostPort)
		if err == nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}

func (e *engine) persistEvent(ctx context.Context, ev *FailureEvent) {
	if e.pool == nil || ev == nil {
		return
	}
	dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	detailsJSON, _ := json.Marshal(ev.Details)

	query := `
		INSERT INTO failure_events (
			id, cluster_id, node_id, event_type, severity, classification,
			from_state, to_state, consecutive_failures, message, details, occurred_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);
	`
	_, _ = e.pool.Exec(dbCtx, query,
		ev.ID, ev.ClusterID, ev.NodeID, string(ev.EventType), string(ev.Severity),
		string(ev.Classification), string(ev.FromState), string(ev.ToState),
		ev.ConsecutiveFailures, ev.Message, detailsJSON, ev.OccurredAt,
	)
}

func (e *engine) persistState(ctx context.Context, info NodeStateInfo) {
	if e.pool == nil {
		return
	}
	dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	query := `
		INSERT INTO node_states (
			node_id, cluster_id, current_state, previous_state,
			consecutive_failures, consecutive_successes, latency_ms,
			last_failure_reason, last_failure_classification,
			in_maintenance, maintenance_reason,
			last_state_change, last_health_check, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, CURRENT_TIMESTAMP)
		ON CONFLICT (node_id) DO UPDATE SET
			current_state = EXCLUDED.current_state,
			previous_state = EXCLUDED.previous_state,
			consecutive_failures = EXCLUDED.consecutive_failures,
			consecutive_successes = EXCLUDED.consecutive_successes,
			latency_ms = EXCLUDED.latency_ms,
			last_failure_reason = EXCLUDED.last_failure_reason,
			last_failure_classification = EXCLUDED.last_failure_classification,
			in_maintenance = EXCLUDED.in_maintenance,
			maintenance_reason = EXCLUDED.maintenance_reason,
			last_state_change = EXCLUDED.last_state_change,
			last_health_check = EXCLUDED.last_health_check,
			updated_at = CURRENT_TIMESTAMP;
	`
	_, _ = e.pool.Exec(dbCtx, query,
		info.NodeID, info.ClusterID, string(info.CurrentState), string(info.PreviousState),
		info.ConsecutiveFailures, info.ConsecutiveSuccesses, info.LatencyMs,
		info.LastFailureReason, string(info.LastFailureClassification),
		info.InMaintenance, info.MaintenanceReason,
		info.LastStateChange, info.LastHealthCheck,
	)
}

// API Methods:

func (e *engine) GetNodeState(ctx context.Context, nodeID string) (*NodeStateInfo, error) {
	e.mu.RLock()
	sm, ok := e.stateMachines[nodeID]
	e.mu.RUnlock()

	if !ok {
		// Look up in database
		if e.pool != nil {
			var info NodeStateInfo
			var cState, pState, fClass string
			query := `
				SELECT node_id, cluster_id, current_state, previous_state,
				       consecutive_failures, consecutive_successes, latency_ms,
				       last_failure_reason, last_failure_classification,
				       in_maintenance, maintenance_reason, last_state_change, last_health_check
				FROM node_states WHERE node_id = $1;
			`
			err := e.pool.QueryRow(ctx, query, nodeID).Scan(
				&info.NodeID, &info.ClusterID, &cState, &pState,
				&info.ConsecutiveFailures, &info.ConsecutiveSuccesses, &info.LatencyMs,
				&info.LastFailureReason, &fClass,
				&info.InMaintenance, &info.MaintenanceReason,
				&info.LastStateChange, &info.LastHealthCheck,
			)
			if err == nil {
				info.CurrentState = NodeState(cState)
				info.PreviousState = NodeState(pState)
				info.LastFailureClassification = FailureClassification(fClass)
				info.Thresholds = e.cfg
				return &info, nil
			}
		}
		return nil, ErrNodeNotFound
	}

	info := sm.Info()
	return &info, nil
}

func (e *engine) GetClusterFailures(ctx context.Context, clusterID string) (*ClusterFailuresSummary, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	summary := &ClusterFailuresSummary{
		ClusterID:     clusterID,
		OverallStatus: "healthy",
		CheckedAt:     time.Now().UTC(),
	}

	var activeFailures []*FailureEvent
	for _, sm := range e.stateMachines {
		info := sm.Info()
		summary.TotalNodes++
		switch info.CurrentState {
		case StateHealthy:
			summary.HealthyCount++
		case StateSuspected:
			summary.SuspectedCount++
		case StateUnavailable:
			summary.UnavailableCount++
		case StateRecovering:
			summary.RecoveringCount++
		case StateMaintenance:
			summary.MaintenanceCount++
		}
	}

	// Determine overall status
	if summary.UnavailableCount > 0 {
		summary.OverallStatus = "degraded"
		if summary.HealthyCount == 0 {
			summary.OverallStatus = "critical"
		}
	} else if summary.SuspectedCount > 0 {
		summary.OverallStatus = "degraded"
	}

	// Collect recent events
	recentCount := len(e.recentEvents)
	if recentCount > 20 {
		summary.RecentEvents = e.recentEvents[recentCount-20:]
	} else {
		summary.RecentEvents = e.recentEvents
	}

	// Active failures (events for nodes currently not HEALTHY)
	for i := len(e.recentEvents) - 1; i >= 0 && len(activeFailures) < 10; i-- {
		ev := e.recentEvents[i]
		if ev.ToState == StateUnavailable || ev.ToState == StateSuspected {
			activeFailures = append(activeFailures, ev)
		}
	}
	summary.ActiveFailures = activeFailures

	return summary, nil
}

func (e *engine) GetEvents(ctx context.Context, filter EventFilter) ([]*FailureEvent, error) {
	if e.pool == nil {
		e.mu.RLock()
		defer e.mu.RUnlock()
		return e.recentEvents, nil
	}

	query := `
		SELECT id, cluster_id, node_id, event_type, severity, classification,
		       from_state, to_state, consecutive_failures, message, details, occurred_at
		FROM failure_events
		WHERE ($1 = '' OR cluster_id = $1)
		  AND ($2 = '' OR node_id = $2)
		  AND ($3 = '' OR event_type = $3)
		ORDER BY occurred_at DESC
		LIMIT $4 OFFSET $5;
	`
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	rows, err := e.pool.Query(ctx, query,
		filter.ClusterID, filter.NodeID, string(filter.EventType), limit, filter.Offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []*FailureEvent
	for rows.Next() {
		var ev FailureEvent
		var evID uuid.UUID
		var eType, sev, class, fState, tState string
		var detailsJSON []byte

		if err := rows.Scan(
			&evID, &ev.ClusterID, &ev.NodeID, &eType, &sev, &class,
			&fState, &tState, &ev.ConsecutiveFailures, &ev.Message,
			&detailsJSON, &ev.OccurredAt,
		); err != nil {
			return nil, err
		}

		ev.ID = evID
		ev.EventType = EventType(eType)
		ev.Severity = EventSeverity(sev)
		ev.Classification = FailureClassification(class)
		ev.FromState = NodeState(fState)
		ev.ToState = NodeState(tState)
		_ = json.Unmarshal(detailsJSON, &ev.Details)

		events = append(events, &ev)
	}

	return events, nil
}

func (e *engine) GetEventByID(ctx context.Context, idStr string) (*FailureEvent, error) {
	evID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("invalid event uuid format")
	}

	if e.pool == nil {
		e.mu.RLock()
		defer e.mu.RUnlock()
		for _, ev := range e.recentEvents {
			if ev.ID == evID {
				return ev, nil
			}
		}
		return nil, ErrEventNotFound
	}

	query := `
		SELECT id, cluster_id, node_id, event_type, severity, classification,
		       from_state, to_state, consecutive_failures, message, details, occurred_at
		FROM failure_events WHERE id = $1;
	`
	var ev FailureEvent
	var eType, sev, class, fState, tState string
	var detailsJSON []byte

	err = e.pool.QueryRow(ctx, query, evID).Scan(
		&ev.ID, &ev.ClusterID, &ev.NodeID, &eType, &sev, &class,
		&fState, &tState, &ev.ConsecutiveFailures, &ev.Message,
		&detailsJSON, &ev.OccurredAt,
	)
	if err != nil {
		return nil, ErrEventNotFound
	}

	ev.EventType = EventType(eType)
	ev.Severity = EventSeverity(sev)
	ev.Classification = FailureClassification(class)
	ev.FromState = NodeState(fState)
	ev.ToState = NodeState(tState)
	_ = json.Unmarshal(detailsJSON, &ev.Details)

	return &ev, nil
}

func (e *engine) SetMaintenance(ctx context.Context, nodeID string, enabled bool, reason string) (*NodeStateInfo, error) {
	e.mu.Lock()
	sm, ok := e.stateMachines[nodeID]
	if !ok {
		sm = NewStateMachine(nodeID, e.cfg.ClusterID, "replica", e.cfg)
		e.stateMachines[nodeID] = sm
	}
	e.mu.Unlock()

	outcome := sm.SetMaintenance(enabled, reason)
	e.handleOutcome(ctx, outcome)

	info := outcome.CurrentInfo
	return &info, nil
}

func (e *engine) EvaluateFailoverEligibility(ctx context.Context, clusterID string) (*FailoverEligibilityReport, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	primaryNodeID := "primary-1"
	primaryState := StateHealthy
	primaryLSN := ""

	var candidates []ReplicaCandidateInput

	for nodeID, sm := range e.stateMachines {
		info := sm.Info()
		if info.Role == "primary" || nodeID == "primary-1" || nodeID == "postgres-primary" {
			primaryNodeID = nodeID
			primaryState = info.CurrentState
		} else {
			// Query replication metrics from monitoring engine if available
			var lagBytes int64
			var lagDurationMs int64
			var replayLSN string
			syncState := "potential"
			streaming := info.CurrentState != StateUnavailable && info.CurrentState != StateMaintenance

			if e.monEngine != nil {
				repl, err := e.monEngine.GetNodeReplication(ctx, nodeID)
				if err == nil && repl != nil {
					lagBytes = repl.ReplayLagBytes
					lagDurationMs = repl.ReplayLagDuration.Milliseconds()
					replayLSN = repl.ReplayLSN
					syncState = repl.SyncState
					streaming = repl.Streaming
					if primaryLSN == "" && repl.PrimaryLSN != "" {
						primaryLSN = repl.PrimaryLSN
					}
				}
			}

			candidates = append(candidates, ReplicaCandidateInput{
				NodeID:        nodeID,
				State:         info.CurrentState,
				SyncState:     syncState,
				Streaming:     streaming,
				PrimaryLSN:    primaryLSN,
				ReplayLSN:     replayLSN,
				LagBytes:      lagBytes,
				LagDurationMs: lagDurationMs,
			})
		}
	}

	report := e.evaluator.EvaluateFailoverEligibility(
		ctx,
		clusterID,
		primaryNodeID,
		primaryState,
		primaryLSN,
		candidates,
	)

	return report, nil
}

// Detect satisfies the legacy FailureDetector interface.
func (e *engine) Detect(ctx context.Context, nodeID string) (*DetectionResult, error) {
	info, err := e.GetNodeState(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	suspected := info.CurrentState == StateSuspected || info.CurrentState == StateUnavailable
	confidence := 0.0
	if info.CurrentState == StateUnavailable {
		confidence = 1.0
	} else if info.CurrentState == StateSuspected {
		confidence = float64(info.ConsecutiveFailures) / float64(info.Thresholds.UnavailableThreshold)
	}

	return &DetectionResult{
		NodeID:        nodeID,
		SuspectedDown: suspected,
		Confidence:    confidence,
		Reason:        info.LastFailureReason,
		DetectedAt:    info.LastHealthCheck,
	}, nil
}
