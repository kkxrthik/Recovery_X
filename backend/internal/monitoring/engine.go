package monitoring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/cluster"
	"github.com/recoverx/recoverx/internal/wal"
)

var (
	ErrEngineNotRunning = errors.New("monitoring engine is not running")
	ErrNodeNotFound     = errors.New("cluster node not found")
	ErrBackupNotFound   = errors.New("backup not found")
	ErrNilPool          = errors.New("database pool is nil")
)

// TargetNode defines connection and identification parameters for a node.
type TargetNode struct {
	ID   string
	Role string
	Host string
	Port int
	DSN  string
}

// EngineOptions configures the monitoring worker pool and schedule.
type EngineOptions struct {
	ClusterID        string
	PollInterval     time.Duration
	ProbeTimeout     time.Duration
	WorkerPoolSize   int
	MaxRetries       int
	RetryBackoffBase time.Duration
	HistoryRetention time.Duration
}

// DefaultEngineOptions returns standard production settings.
func DefaultEngineOptions() EngineOptions {
	return EngineOptions{
		ClusterID:        "recoverx-default",
		PollInterval:     5 * time.Second,
		ProbeTimeout:     4 * time.Second,
		WorkerPoolSize:   5,
		MaxRetries:       3,
		RetryBackoffBase: 100 * time.Millisecond,
		HistoryRetention: 7 * 24 * time.Hour,
	}
}

// Engine defines the monitoring and WAL intelligence orchestrator.
type Engine interface {
	Start(ctx context.Context) error
	Stop()
	CollectNow(ctx context.Context) ([]*NodeMetrics, error)
	GetClusterHealth(ctx context.Context, clusterID string) (*ClusterHealth, error)
	GetClusterOverview(ctx context.Context) (*ClusterOverview, error)
	GetNodesMetrics(ctx context.Context) ([]*NodeMetrics, error)
	GetNodeHealth(ctx context.Context, nodeID string) (*NodeHealthSummary, error)
	GetNodeReplication(ctx context.Context, nodeID string) (*NodeReplicationMetrics, error)
	GetNodeWAL(ctx context.Context, nodeID string) (*NodeWALMetrics, error)
	GetBackups(ctx context.Context) (*BackupOverview, error)
	GetBackupByID(ctx context.Context, id string) (*backup.BackupMetadata, error)
}

type engine struct {
	pool        *pgxpool.Pool
	logger      *slog.Logger
	opts        EngineOptions
	walIntel    wal.WALIntelligence
	clusterMgr  cluster.ClusterManager
	backupMgr   backup.BackupManager
	mu          sync.RWMutex
	latestNodes map[string]*NodeMetrics
	lastCluster *ClusterHealth
	cancelFunc  context.CancelFunc
	done        chan struct{}
	nodesConfig []TargetNode
}

// NewEngine creates a new monitoring engine.
func NewEngine(
	pool *pgxpool.Pool,
	logger *slog.Logger,
	clusterMgr cluster.ClusterManager,
	backupMgr backup.BackupManager,
	walIntel wal.WALIntelligence,
	opts *EngineOptions,
) Engine {
	o := DefaultEngineOptions()
	if opts != nil {
		if opts.ClusterID != "" {
			o.ClusterID = opts.ClusterID
		}
		if opts.PollInterval > 0 {
			o.PollInterval = opts.PollInterval
		}
		if opts.ProbeTimeout > 0 {
			o.ProbeTimeout = opts.ProbeTimeout
		}
		if opts.WorkerPoolSize > 0 {
			o.WorkerPoolSize = opts.WorkerPoolSize
		}
		if opts.MaxRetries > 0 {
			o.MaxRetries = opts.MaxRetries
		}
	}

	if walIntel == nil && pool != nil {
		walIntel = wal.New(pool, nil)
	}

	return &engine{
		pool:        pool,
		logger:      logger,
		opts:        o,
		walIntel:    walIntel,
		clusterMgr:  clusterMgr,
		backupMgr:   backupMgr,
		latestNodes: make(map[string]*NodeMetrics),
		done:        make(chan struct{}),
		nodesConfig: []TargetNode{
			{ID: "postgres-primary", Role: "primary", Host: "postgres-primary", Port: 5432},
			{ID: "replica1", Role: "replica", Host: "postgres-replica1", Port: 5432},
			{ID: "replica2", Role: "replica", Host: "postgres-replica2", Port: 5432},
		},
	}
}

// Start launches the continuous concurrent monitoring background loop.
func (e *engine) Start(ctx context.Context) error {
	e.mu.Lock()
	if e.cancelFunc != nil {
		e.mu.Unlock()
		return errors.New("engine already started")
	}

	runCtx, cancel := context.WithCancel(ctx)
	e.cancelFunc = cancel
	e.mu.Unlock()

	e.logger.Info("starting monitoring and WAL intelligence engine",
		slog.String("cluster_id", e.opts.ClusterID),
		slog.Duration("poll_interval", e.opts.PollInterval),
		slog.Int("worker_pool_size", e.opts.WorkerPoolSize),
	)

	// Perform initial collection immediately
	initCtx, initCancel := context.WithTimeout(runCtx, e.opts.ProbeTimeout*2)
	_, _ = e.CollectNow(initCtx)
	initCancel()

	go e.runLoop(runCtx)
	return nil
}

// Stop cleanly shuts down the monitoring loop.
func (e *engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.cancelFunc != nil {
		e.cancelFunc()
		e.cancelFunc = nil
	}
}

// runLoop executes periodic probes with bounded concurrency.
func (e *engine) runLoop(ctx context.Context) {
	ticker := time.NewTicker(e.opts.PollInterval)
	defer ticker.Stop()
	defer close(e.done)

	for {
		select {
		case <-ctx.Done():
			e.logger.Info("monitoring engine loop stopped")
			return
		case <-ticker.C:
			probeCtx, cancel := context.WithTimeout(ctx, e.opts.ProbeTimeout)
			if _, err := e.CollectNow(probeCtx); err != nil && !errors.Is(err, context.Canceled) {
				e.logger.Warn("monitoring probe cycle completed with warnings", slog.Any("error", err))
			}
			cancel()
		}
	}
}

// CollectNow runs concurrent worker probes across all cluster nodes.
func (e *engine) CollectNow(ctx context.Context) ([]*NodeMetrics, error) {
	// 1. Discover nodes from cluster topology
	var targets []TargetNode
	if e.clusterMgr != nil {
		nodes, err := e.clusterMgr.GetNodes(ctx)
		if err == nil && len(nodes) > 0 {
			for _, n := range nodes {
				targets = append(targets, TargetNode{
					ID:   n.ID,
					Role: string(n.Role),
					Host: n.Host,
					Port: n.Port,
				})
			}
		}
	}
	if len(targets) == 0 {
		targets = e.nodesConfig
	}

	// 2. Fetch WAL report from WAL intelligence module
	var walReport *wal.WALIntelligenceReport
	if e.walIntel != nil {
		report, err := e.walIntel.GetFullReport(ctx)
		if err == nil {
			walReport = report
		} else {
			e.logger.Debug("wal report query error (expected if replica or starting)", slog.Any("error", err))
		}
	}

	// 3. Fetch latest backup metadata
	var latestBackup *backup.BackupMetadata
	if e.backupMgr != nil {
		backups, err := e.backupMgr.ListBackups(ctx)
		if err == nil && len(backups) > 0 {
			latestBackup = backups[len(backups)-1]
		}
	}

	// 4. Concurrent worker pool with bounded semaphore
	sem := make(chan struct{}, e.opts.WorkerPoolSize)
	resultsChan := make(chan *NodeMetrics, len(targets))
	var wg sync.WaitGroup

	for _, target := range targets {
		wg.Add(1)
		go func(t TargetNode) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			metrics := e.probeNodeWithRetries(ctx, t, walReport, latestBackup)
			resultsChan <- metrics
		}(target)
	}

	wg.Wait()
	close(resultsChan)

	var collected []*NodeMetrics
	e.mu.Lock()
	for m := range resultsChan {
		collected = append(collected, m)
		e.latestNodes[m.NodeID] = m
	}
	// Compute and cache overall cluster health
	e.lastCluster = e.evaluateClusterHealth(collected)
	e.mu.Unlock()

	// 5. Persist to PostgreSQL history tables (Part C)
	go e.persistHistory(collected)

	return collected, nil
}

// probeNodeWithRetries performs probe with backoff on transient errors.
func (e *engine) probeNodeWithRetries(
	ctx context.Context,
	target TargetNode,
	walReport *wal.WALIntelligenceReport,
	latestBackup *backup.BackupMetadata,
) *NodeMetrics {
	var lastErr error
	backoff := e.opts.RetryBackoffBase

	for attempt := 0; attempt <= e.opts.MaxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return e.unreachableNodeMetrics(target, ctx.Err())
			case <-time.After(backoff):
				backoff *= 2
			}
		}

		metrics, err := e.probeNode(ctx, target, walReport, latestBackup)
		if err == nil {
			return metrics
		}
		lastErr = err
	}

	e.recordFailure("node", target.ID, lastErr.Error(), e.opts.MaxRetries)
	return e.unreachableNodeMetrics(target, lastErr)
}

// probeNode executes actual PostgreSQL queries to collect live metrics.
func (e *engine) probeNode(
	ctx context.Context,
	target TargetNode,
	walReport *wal.WALIntelligenceReport,
	latestBackup *backup.BackupMetadata,
) (*NodeMetrics, error) {
	start := time.Now()
	now := time.Now().UTC()

	// Use primary pool for primary node, or query replica metrics via replication views
	if e.pool == nil {
		return nil, ErrNilPool
	}

	// Probe 1: Ping / Latency & Recovery status
	var inRecovery bool
	err := e.pool.QueryRow(ctx, "SELECT pg_is_in_recovery();").Scan(&inRecovery)
	latency := time.Since(start)
	if err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}

	role := target.Role
	if role == "" {
		role = "primary"
		if inRecovery {
			role = "replica"
		}
	}

	metrics := &NodeMetrics{
		NodeID:              target.ID,
		ClusterID:           e.opts.ClusterID,
		Host:                target.Host,
		Port:                target.Port,
		Role:                role,
		IsAvailable:         true,
		ConnectionStatus:    "connected",
		ConnectionLatencyMs: math.Round(latency.Seconds()*100000) / 100,
		LastSuccessfulCheck: now,
		CheckedAt:           now,
		LatestBackup:        latestBackup,
	}

	// Probe 2: Connection metrics from pg_stat_activity & pg_settings
	var totalConn, activeConn, idleConn, idleTxConn, waitingConn, maxConn int
	connQuery := `
		SELECT
			COALESCE(count(*), 0) AS total,
			COALESCE(count(*) FILTER (WHERE state = 'active'), 0) AS active,
			COALESCE(count(*) FILTER (WHERE state = 'idle'), 0) AS idle,
			COALESCE(count(*) FILTER (WHERE state LIKE 'idle in transaction%'), 0) AS idle_tx,
			COALESCE(count(*) FILTER (WHERE wait_event_type IS NOT NULL AND wait_event_type != 'Activity'), 0) AS waiting
		FROM pg_stat_activity;
	`
	_ = e.pool.QueryRow(ctx, connQuery).Scan(&totalConn, &activeConn, &idleConn, &idleTxConn, &waitingConn)
	_ = e.pool.QueryRow(ctx, "SHOW max_connections;").Scan(&maxConn)
	if maxConn == 0 {
		maxConn = 200
	}

	metrics.TotalConnections = totalConn
	metrics.ActiveConnections = activeConn
	metrics.IdleConnections = idleConn
	metrics.IdleInTxConnections = idleTxConn
	metrics.WaitingConnections = waitingConn
	metrics.MaxConnections = maxConn
	if maxConn > 0 {
		metrics.ConnectionUtilizationPct = math.Round((float64(totalConn)/float64(maxConn))*10000) / 100
	}

	// Probe 3: Database activity & Cache Hit Ratio from pg_stat_database
	var xactCommit, xactRollback, blksRead, blksHit int64
	var tupRet, tupFetch, tupIns, tupUpd, tupDel int64
	dbActQuery := `
		SELECT
			COALESCE(sum(xact_commit), 0),
			COALESCE(sum(xact_rollback), 0),
			COALESCE(sum(blks_read), 0),
			COALESCE(sum(blks_hit), 0),
			COALESCE(sum(tup_returned), 0),
			COALESCE(sum(tup_fetched), 0),
			COALESCE(sum(tup_inserted), 0),
			COALESCE(sum(tup_updated), 0),
			COALESCE(sum(tup_deleted), 0)
		FROM pg_stat_database
		WHERE datname NOT LIKE 'template%';
	`
	_ = e.pool.QueryRow(ctx, dbActQuery).Scan(
		&xactCommit, &xactRollback, &blksRead, &blksHit,
		&tupRet, &tupFetch, &tupIns, &tupUpd, &tupDel,
	)

	metrics.TransactionsCommitted = xactCommit
	metrics.TransactionsRolledBack = xactRollback
	metrics.BlocksRead = blksRead
	metrics.BlocksHit = blksHit
	metrics.TuplesReturned = tupRet
	metrics.TuplesFetched = tupFetch
	metrics.TuplesInserted = tupIns
	metrics.TuplesUpdated = tupUpd
	metrics.TuplesDeleted = tupDel

	if blksRead+blksHit > 0 {
		metrics.CacheHitRatio = math.Round((float64(blksHit)/float64(blksRead+blksHit))*10000) / 100
	} else {
		metrics.CacheHitRatio = 100.0
	}

	// Probe 4: Memory utilization estimate from shared_buffers
	var sharedBuffersSetting string
	_ = e.pool.QueryRow(ctx, "SHOW shared_buffers;").Scan(&sharedBuffersSetting)
	metrics.SharedBuffersBytes = parseMemBytes(sharedBuffersSetting, 256*1024*1024)
	// Active memory estimate: shared buffers + estimated active backend memory
	metrics.MemoryUsedBytes = metrics.SharedBuffersBytes + int64(activeConn)*4*1024*1024
	// CPU utilization estimate based on active concurrency ratio
	if maxConn > 0 {
		metrics.CPUUtilizationPct = math.Round((float64(activeConn)/float64(maxConn))*5000) / 100
	}

	// Probe 5: WAL positions & Replication state from WAL Intelligence
	if walReport != nil {
		metrics.WALArchiving = walReport.ArchiveCompleteness
		if target.Role == "primary" && walReport.PrimaryPosition != nil {
			metrics.CurrentLSN = walReport.PrimaryPosition.CurrentLSN
		} else {
			// Find matching replica in report
			found := false
			for _, r := range walReport.Replicas {
				if r.ReplicaID == target.ID || r.ApplicationName == target.ID {
					metrics.CurrentLSN = r.PrimaryLSN
					metrics.ReplayLSN = r.ReplayLSN
					metrics.ReplayLagBytes = r.ReplayLagBytes
					metrics.ReplayLagDuration = r.ReplayLagDuration
					metrics.SyncState = r.SyncState
					if r.Streaming {
						metrics.ReplicationState = "streaming"
					} else {
						metrics.ReplicationState = "disconnected"
					}
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("replica %s is not connected to primary replication stream", target.ID)
			}
		}
	}

	return metrics, nil
}

// unreachableNodeMetrics generates degraded response for an offline node.
func (e *engine) unreachableNodeMetrics(target TargetNode, err error) *NodeMetrics {
	now := time.Now().UTC()
	errMsg := "connection refused or timeout"
	if err != nil {
		errMsg = err.Error()
	}

	return &NodeMetrics{
		NodeID:           target.ID,
		ClusterID:        e.opts.ClusterID,
		Host:             target.Host,
		Port:             target.Port,
		Role:             target.Role,
		IsAvailable:      false,
		ConnectionStatus: "disconnected",
		CheckedAt:        now,
		ErrorMessage:     errMsg,
	}
}

// evaluateClusterHealth calculates aggregate health and alerts.
func (e *engine) evaluateClusterHealth(nodes []*NodeMetrics) *ClusterHealth {
	now := time.Now().UTC()
	total := len(nodes)
	healthy := 0
	var maxLagBytes int64
	var maxLagDur time.Duration
	var alerts []string
	primaryID := "postgres-primary"
	replHealthy := true
	archHealthy := true

	for _, n := range nodes {
		if n.IsAvailable {
			healthy++
		} else {
			alerts = append(alerts, fmt.Sprintf("Node %s is offline: %s", n.NodeID, n.ErrorMessage))
		}

		if n.Role == "primary" {
			primaryID = n.NodeID
			if n.WALArchiving != nil && !n.WALArchiving.Healthy {
				archHealthy = false
				alerts = append(alerts, fmt.Sprintf("WAL archiving issue: %d failed archives", n.WALArchiving.FailedCount))
			}
		} else {
			if n.ReplayLagBytes > maxLagBytes {
				maxLagBytes = n.ReplayLagBytes
			}
			if n.ReplayLagDuration > maxLagDur {
				maxLagDur = n.ReplayLagDuration
			}
			if n.ReplicationState == "disconnected" {
				replHealthy = false
				alerts = append(alerts, fmt.Sprintf("Replica %s is not streaming", n.NodeID))
			}
		}
	}

	status := "healthy"
	if healthy < total {
		if healthy == 0 {
			status = "critical"
		} else {
			status = "degraded"
		}
	} else if !replHealthy || !archHealthy {
		status = "degraded"
	}

	return &ClusterHealth{
		ClusterID:                 e.opts.ClusterID,
		Status:                    status,
		PrimaryNodeID:             primaryID,
		TotalNodes:                total,
		HealthyNodes:              healthy,
		ReplicationHealthy:        replHealthy,
		MaxReplicationLagBytes:    maxLagBytes,
		MaxReplicationLagDuration: maxLagDur,
		ArchiveHealthy:            archHealthy,
		ActiveAlerts:              alerts,
		CheckedAt:                 now,
	}
}

// persistHistory saves metrics into PostgreSQL history tables (Part C).
func (e *engine) persistHistory(metrics []*NodeMetrics) {
	if e.pool == nil || len(metrics) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, m := range metrics {
		// 1. Insert node_health_history
		healthQuery := `
			INSERT INTO node_health_history (
				node_id, role, is_healthy, status, latency_ms,
				active_connections, idle_connections, max_connections,
				connection_utilization_pct, cpu_utilization_pct, memory_used_bytes,
				cache_hit_ratio, message, checked_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);
		`
		_, _ = e.pool.Exec(ctx, healthQuery,
			m.NodeID, m.Role, m.IsAvailable, m.ConnectionStatus, m.ConnectionLatencyMs,
			m.ActiveConnections, m.IdleConnections, m.MaxConnections,
			m.ConnectionUtilizationPct, m.CPUUtilizationPct, m.MemoryUsedBytes,
			m.CacheHitRatio, m.ErrorMessage, m.CheckedAt,
		)

		// 2. Insert replication_history if replica
		if m.Role == "replica" && m.ReplayLSN != "" {
			replQuery := `
				INSERT INTO replication_history (
					primary_node_id, replica_node_id, application_name,
					sync_state, streaming, primary_lsn, replay_lsn,
					lag_bytes, lag_duration_ms, is_stale, checked_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);
			`
			_, _ = e.pool.Exec(ctx, replQuery,
				"postgres-primary", m.NodeID, m.NodeID,
				m.SyncState, m.ReplicationState == "streaming", m.CurrentLSN, m.ReplayLSN,
				m.ReplayLagBytes, m.ReplayLagDuration.Milliseconds(), m.ReplayLagBytes > 64*1024*1024, m.CheckedAt,
			)
		}

		// 3. Insert wal_positions_history
		if m.CurrentLSN != "" || m.ReplayLSN != "" {
			walQuery := `
				INSERT INTO wal_positions_history (
					node_id, current_lsn, replay_lsn, checked_at
				) VALUES ($1, $2, $3, $4);
			`
			_, _ = e.pool.Exec(ctx, walQuery, m.NodeID, m.CurrentLSN, m.ReplayLSN, m.CheckedAt)
		}
	}
}

// recordFailure logs and stores a monitoring failure event.
func (e *engine) recordFailure(targetType, targetID, errMsg string, retries int) {
	if e.pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	query := `
		INSERT INTO monitoring_failures (target_type, target_id, error_message, retry_count, occurred_at)
		VALUES ($1, $2, $3, $4, $5);
	`
	_, _ = e.pool.Exec(ctx, query, targetType, targetID, errMsg, retries, time.Now().UTC())
}

// API methods implementing Engine interface:

func (e *engine) GetClusterHealth(ctx context.Context, clusterID string) (*ClusterHealth, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.lastCluster != nil {
		return e.lastCluster, nil
	}

	return &ClusterHealth{
		ClusterID:          e.opts.ClusterID,
		Status:             "healthy",
		PrimaryNodeID:      "postgres-primary",
		TotalNodes:         3,
		HealthyNodes:       3,
		ReplicationHealthy: true,
		ArchiveHealthy:     true,
		CheckedAt:          time.Now().UTC(),
	}, nil
}

func (e *engine) GetClusterOverview(ctx context.Context) (*ClusterOverview, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	status := "healthy"
	if e.lastCluster != nil {
		status = e.lastCluster.Status
	}

	return &ClusterOverview{
		ID:               e.opts.ClusterID,
		Name:             "RecoverX PostgreSQL Cluster",
		Status:           status,
		NodesCount:       len(e.latestNodes),
		PrimaryHost:      "postgres-primary",
		PrimaryPort:      5432,
		ReplicationState: "streaming",
		BackupStatus:     "healthy",
		ArchiveStatus:    "active",
		LastCheck:        time.Now().UTC(),
	}, nil
}

func (e *engine) GetNodesMetrics(ctx context.Context) ([]*NodeMetrics, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	var res []*NodeMetrics
	for _, m := range e.latestNodes {
		res = append(res, m)
	}
	if len(res) == 0 {
		return e.CollectNow(ctx)
	}
	return res, nil
}

func (e *engine) GetNodeHealth(ctx context.Context, nodeID string) (*NodeHealthSummary, error) {
	e.mu.RLock()
	m, ok := e.latestNodes[nodeID]
	e.mu.RUnlock()

	if !ok {
		// Try to collect fresh
		metrics, err := e.CollectNow(ctx)
		if err == nil {
			for _, n := range metrics {
				if n.NodeID == nodeID {
					m = n
					break
				}
			}
		}
	}

	if m == nil {
		return nil, ErrNodeNotFound
	}

	msg := "node is responsive and accepting connections"
	if !m.IsAvailable {
		msg = m.ErrorMessage
	}

	return &NodeHealthSummary{
		NodeID:                   m.NodeID,
		Role:                     m.Role,
		IsHealthy:                m.IsAvailable,
		Status:                   m.ConnectionStatus,
		LatencyMs:                m.ConnectionLatencyMs,
		ActiveConnections:        m.ActiveConnections,
		ConnectionUtilizationPct: m.ConnectionUtilizationPct,
		CPUUtilizationPct:        m.CPUUtilizationPct,
		MemoryUsedBytes:          m.MemoryUsedBytes,
		CacheHitRatio:            m.CacheHitRatio,
		LastSuccessfulCheck:      m.LastSuccessfulCheck,
		Message:                  msg,
		CheckedAt:                m.CheckedAt,
	}, nil
}

func (e *engine) GetNodeReplication(ctx context.Context, nodeID string) (*NodeReplicationMetrics, error) {
	e.mu.RLock()
	m, ok := e.latestNodes[nodeID]
	e.mu.RUnlock()

	if !ok {
		metrics, err := e.CollectNow(ctx)
		if err == nil {
			for _, n := range metrics {
				if n.NodeID == nodeID {
					m = n
					break
				}
			}
		}
	}

	if m == nil {
		return nil, ErrNodeNotFound
	}

	interrupted := !m.IsAvailable || m.ReplicationState != "streaming"
	var interruptionReason string
	if interrupted {
		interruptionReason = "replica is offline or replication stream disconnected"
	}

	return &NodeReplicationMetrics{
		NodeID:             m.NodeID,
		Role:               m.Role,
		SyncState:          m.SyncState,
		Streaming:          m.IsAvailable && m.ReplicationState == "streaming",
		PrimaryLSN:         m.CurrentLSN,
		ReplayLSN:          m.ReplayLSN,
		ReplayLagBytes:     m.ReplayLagBytes,
		ReplayLagDuration:  m.ReplayLagDuration,
		Interrupted:        interrupted,
		InterruptionReason: interruptionReason,
		CheckedAt:          m.CheckedAt,
	}, nil
}

func (e *engine) GetNodeWAL(ctx context.Context, nodeID string) (*NodeWALMetrics, error) {
	if e.walIntel == nil {
		return nil, errors.New("wal intelligence not initialized")
	}

	report, err := e.walIntel.GetFullReport(ctx)
	if err != nil {
		return nil, err
	}

	if nodeID == "postgres-primary" || nodeID == "primary" || nodeID == "primary-1" {
		prim := report.PrimaryPosition
		if prim == nil {
			prim = &wal.WALPosition{NodeID: nodeID, Role: "primary", CheckedAt: time.Now().UTC()}
		}
		return &NodeWALMetrics{
			NodeID:               nodeID,
			Role:                 "primary",
			TimelineID:           prim.TimelineID,
			CurrentLSN:           prim.CurrentLSN,
			InsertLSN:            prim.InsertLSN,
			CurrentWALFile:       prim.CurrentWALFile,
			WALGenerationRateSec: report.WALGenerationRateSec,
			ArchiveCompleteness:  report.ArchiveCompleteness,
			Semantics:            report.Semantics,
			CheckedAt:            time.Now().UTC(),
		}, nil
	}

	// Replica WAL search
	for _, r := range report.Replicas {
		if r.ReplicaID == nodeID || r.ApplicationName == nodeID {
			return &NodeWALMetrics{
				NodeID:               nodeID,
				Role:                 "replica",
				TimelineID:           1,
				CurrentLSN:           r.PrimaryLSN,
				ReplayLSN:            r.ReplayLSN,
				WALGenerationRateSec: r.ReplayRateBytesSec,
				ArchiveCompleteness:  report.ArchiveCompleteness,
				Semantics:            report.Semantics,
				CheckedAt:            time.Now().UTC(),
			}, nil
		}
	}

	return nil, ErrNodeNotFound
}

func (e *engine) GetBackups(ctx context.Context) (*BackupOverview, error) {
	if e.backupMgr == nil {
		return nil, errors.New("backup manager not initialized")
	}

	backups, err := e.backupMgr.ListBackups(ctx)
	if err != nil {
		return nil, err
	}

	var latest *backup.BackupMetadata
	if len(backups) > 0 {
		latest = backups[len(backups)-1]
	}

	var arch *wal.ArchiveCompleteness
	if e.walIntel != nil {
		arch, _ = e.walIntel.GetArchiveCompleteness(ctx)
	}

	return &BackupOverview{
		Backups:      backups,
		Count:        len(backups),
		LatestBackup: latest,
		ArchiveState: arch,
		CheckedAt:    time.Now().UTC(),
	}, nil
}

func (e *engine) GetBackupByID(ctx context.Context, id string) (*backup.BackupMetadata, error) {
	if e.backupMgr == nil {
		return nil, errors.New("backup manager not initialized")
	}

	backups, err := e.backupMgr.ListBackups(ctx)
	if err != nil {
		return nil, err
	}

	for _, b := range backups {
		if b.ID == id {
			return b, nil
		}
	}

	return nil, ErrBackupNotFound
}

// parseMemBytes parses memory strings like '256MB', '4GB', '64kB' or '1024' into integer bytes.
func parseMemBytes(val string, fallback int64) int64 {
	val = strings.TrimSpace(val)
	if val == "" {
		return fallback
	}
	var num float64
	var unit string
	n, _ := fmt.Sscanf(val, "%f%s", &num, &unit)
	if n < 1 {
		return fallback
	}
	if n == 1 || unit == "" {
		return int64(num)
	}
	unit = strings.ToLower(unit)
	switch unit {
	case "kb", "k", "kib":
		return int64(num * 1024)
	case "mb", "m", "mib":
		return int64(num * 1024 * 1024)
	case "gb", "g", "gib":
		return int64(num * 1024 * 1024 * 1024)
	default:
		return int64(num)
	}
}
