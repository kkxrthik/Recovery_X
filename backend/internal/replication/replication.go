package replication

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrNodeNotFound   = errors.New("replication node not found")
	ErrSlotNotFound   = errors.New("replication slot not found")
	ErrNoPool         = errors.New("database pool is nil")
)

// LagStatus represents replication lag details for a replica node.
type LagStatus struct {
	NodeID          string        `json:"node_id"`
	ApplicationName string        `json:"application_name"`
	ClientAddr      string        `json:"client_addr"`
	SyncState       string        `json:"sync_state"` // sync, async, potential, quorum
	LagBytes        int64         `json:"lag_bytes"`
	LagDuration     time.Duration `json:"lag_duration"`
	CurrentWAL      string        `json:"current_wal"`
	LastReplayLSN   string        `json:"last_replay_lsn"`
	UpdatedTime     time.Time     `json:"updated_time"`
}

// SlotInfo represents a PostgreSQL replication slot status.
type SlotInfo struct {
	SlotName   string `json:"slot_name"`
	Plugin     string `json:"plugin"`
	SlotType   string `json:"slot_type"` // physical or logical
	Active     bool   `json:"active"`
	RestartLSN string `json:"restart_lsn"`
	WALStatus  string `json:"wal_status"` // normal, reserved, extended, lost
}

// StreamStatus represents the replication stream health and LSN positions.
type StreamStatus struct {
	NodeID          string    `json:"node_id"`
	ApplicationName string    `json:"application_name"`
	Streaming       bool      `json:"streaming"`
	SentLSN         string    `json:"sent_lsn"`
	WriteLSN        string    `json:"write_lsn"`
	FlushLSN        string    `json:"flush_lsn"`
	ReplayLSN       string    `json:"replay_lsn"`
	SyncState       string    `json:"sync_state"`
	ConnectedAt     time.Time `json:"connected_at"`
}

// DesyncReport provides diagnostics on whether a replica requires re-cloning.
type DesyncReport struct {
	NodeID           string    `json:"node_id"`
	NeedsResync      bool      `json:"needs_resync"`
	Reason           string    `json:"reason"`
	SlotName         string    `json:"slot_name"`
	SlotActive       bool      `json:"slot_active"`
	WALStatus        string    `json:"wal_status"`
	PrimaryLSN       string    `json:"primary_lsn"`
	ReplicaReplayLSN string    `json:"replica_replay_lsn"`
	LagBytes         int64     `json:"lag_bytes"`
	CheckedAt        time.Time `json:"checked_at"`
}

// ClusterReplicationOverview summarizes replication across all connected replicas.
type ClusterReplicationOverview struct {
	PrimaryLSN string          `json:"primary_lsn"`
	InRecovery bool            `json:"in_recovery"`
	Replicas   []*LagStatus    `json:"replicas"`
	Slots      []*SlotInfo     `json:"slots"`
	CheckedAt  time.Time       `json:"checked_at"`
}

// ReplicationMonitor monitors replication state, lag, slots, and desync conditions.
type ReplicationMonitor interface {
	GetLag(ctx context.Context, nodeID string) (*LagStatus, error)
	GetSlots(ctx context.Context) ([]*SlotInfo, error)
	StreamStatus(ctx context.Context, nodeID string) (*StreamStatus, error)
	GetOverview(ctx context.Context) (*ClusterReplicationOverview, error)
	CheckDesync(ctx context.Context, nodeID string, slotName string) (*DesyncReport, error)
}

type replicationMonitor struct {
	pool *pgxpool.Pool
}

// New creates a new ReplicationMonitor with the provided pgxpool.Pool.
func New(pool *pgxpool.Pool) ReplicationMonitor {
	return &replicationMonitor{pool: pool}
}

// GetLag returns current lag status for a specific replica node (by application_name or client_addr).
func (r *replicationMonitor) GetLag(ctx context.Context, nodeID string) (*LagStatus, error) {
	if r.pool == nil {
		return nil, ErrNoPool
	}

	query := `
		SELECT
			COALESCE(application_name, ''),
			COALESCE(client_addr::text, ''),
			COALESCE(sync_state, 'async'),
			pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn) AS lag_bytes,
			COALESCE(EXTRACT(EPOCH FROM replay_lag), 0) AS lag_seconds,
			pg_current_wal_lsn()::text,
			COALESCE(replay_lsn::text, '0/0')
		FROM pg_stat_replication
		WHERE application_name = $1 OR client_addr::text = $1;
	`

	var appName, clientAddr, syncState, currentWAL, lastReplay string
	var lagBytes int64
	var lagSeconds float64

	err := r.pool.QueryRow(ctx, query, nodeID).Scan(
		&appName,
		&clientAddr,
		&syncState,
		&lagBytes,
		&lagSeconds,
		&currentWAL,
		&lastReplay,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
		}
		return nil, fmt.Errorf("query pg_stat_replication for node %s: %w", nodeID, err)
	}

	return &LagStatus{
		NodeID:          nodeID,
		ApplicationName: appName,
		ClientAddr:      clientAddr,
		SyncState:       syncState,
		LagBytes:        lagBytes,
		LagDuration:     time.Duration(lagSeconds * float64(time.Second)),
		CurrentWAL:      currentWAL,
		LastReplayLSN:   lastReplay,
		UpdatedTime:     time.Now().UTC(),
	}, nil
}

// GetSlots returns all configured PostgreSQL physical and logical replication slots.
func (r *replicationMonitor) GetSlots(ctx context.Context) ([]*SlotInfo, error) {
	if r.pool == nil {
		return nil, ErrNoPool
	}

	query := `
		SELECT
			slot_name,
			COALESCE(plugin, ''),
			slot_type,
			active,
			COALESCE(restart_lsn::text, '0/0'),
			COALESCE(wal_status, 'normal')
		FROM pg_replication_slots
		ORDER BY slot_name ASC;
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query pg_replication_slots: %w", err)
	}
	defer rows.Close()

	var slots []*SlotInfo
	for rows.Next() {
		var s SlotInfo
		if err := rows.Scan(&s.SlotName, &s.Plugin, &s.SlotType, &s.Active, &s.RestartLSN, &s.WALStatus); err != nil {
			return nil, fmt.Errorf("scan slot row: %w", err)
		}
		slots = append(slots, &s)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}

	return slots, nil
}

// StreamStatus returns detailed streaming positions for a connected standby.
func (r *replicationMonitor) StreamStatus(ctx context.Context, nodeID string) (*StreamStatus, error) {
	if r.pool == nil {
		return nil, ErrNoPool
	}

	query := `
		SELECT
			application_name,
			state = 'streaming' AS is_streaming,
			COALESCE(sent_lsn::text, '0/0'),
			COALESCE(write_lsn::text, '0/0'),
			COALESCE(flush_lsn::text, '0/0'),
			COALESCE(replay_lsn::text, '0/0'),
			COALESCE(sync_state, 'async'),
			COALESCE(backend_start, CURRENT_TIMESTAMP)
		FROM pg_stat_replication
		WHERE application_name = $1 OR client_addr::text = $1;
	`

	var s StreamStatus
	s.NodeID = nodeID
	err := r.pool.QueryRow(ctx, query, nodeID).Scan(
		&s.ApplicationName,
		&s.Streaming,
		&s.SentLSN,
		&s.WriteLSN,
		&s.FlushLSN,
		&s.ReplayLSN,
		&s.SyncState,
		&s.ConnectedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
		}
		return nil, fmt.Errorf("query stream status for %s: %w", nodeID, err)
	}

	return &s, nil
}

// GetOverview summarizes the entire cluster replication status from the primary.
func (r *replicationMonitor) GetOverview(ctx context.Context) (*ClusterReplicationOverview, error) {
	if r.pool == nil {
		return nil, ErrNoPool
	}

	var inRecovery bool
	var primaryLSN string

	rowErr := r.pool.QueryRow(ctx, "SELECT pg_is_in_recovery();").Scan(&inRecovery)
	if rowErr != nil {
		return nil, fmt.Errorf("check recovery status: %w", rowErr)
	}

	if !inRecovery {
		if err := r.pool.QueryRow(ctx, "SELECT pg_current_wal_lsn()::text;").Scan(&primaryLSN); err != nil {
			return nil, fmt.Errorf("query primary WAL LSN: %w", err)
		}
	} else {
		primaryLSN = "in_recovery"
	}

	slots, err := r.GetSlots(ctx)
	if err != nil {
		return nil, fmt.Errorf("get slots overview: %w", err)
	}

	query := `
		SELECT
			COALESCE(application_name, ''),
			COALESCE(client_addr::text, ''),
			COALESCE(sync_state, 'async'),
			CASE WHEN pg_is_in_recovery() THEN 0 ELSE pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn) END AS lag_bytes,
			COALESCE(EXTRACT(EPOCH FROM replay_lag), 0) AS lag_seconds,
			COALESCE(replay_lsn::text, '0/0')
		FROM pg_stat_replication;
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query replication overview: %w", err)
	}
	defer rows.Close()

	var replicas []*LagStatus
	for rows.Next() {
		var appName, clientAddr, syncState, replayLSN string
		var lagBytes int64
		var lagSeconds float64

		if err := rows.Scan(&appName, &clientAddr, &syncState, &lagBytes, &lagSeconds, &replayLSN); err != nil {
			return nil, fmt.Errorf("scan replication overview row: %w", err)
		}

		replicas = append(replicas, &LagStatus{
			NodeID:          appName,
			ApplicationName: appName,
			ClientAddr:      clientAddr,
			SyncState:       syncState,
			LagBytes:        lagBytes,
			LagDuration:     time.Duration(lagSeconds * float64(time.Second)),
			CurrentWAL:      primaryLSN,
			LastReplayLSN:   replayLSN,
			UpdatedTime:     time.Now().UTC(),
		})
	}

	return &ClusterReplicationOverview{
		PrimaryLSN: primaryLSN,
		InRecovery: inRecovery,
		Replicas:   replicas,
		Slots:      slots,
		CheckedAt:  time.Now().UTC(),
	}, nil
}

// CheckDesync identifies whether a replica has fallen out of sync and requires a new base backup.
func (r *replicationMonitor) CheckDesync(ctx context.Context, nodeID string, slotName string) (*DesyncReport, error) {
	if r.pool == nil {
		return nil, ErrNoPool
	}

	report := &DesyncReport{
		NodeID:    nodeID,
		SlotName:  slotName,
		CheckedAt: time.Now().UTC(),
	}

	// 1. Inspect replication slot
	var active bool
	var walStatus, restartLSN string
	slotQuery := `
		SELECT active, COALESCE(wal_status, 'normal'), COALESCE(restart_lsn::text, '0/0')
		FROM pg_replication_slots
		WHERE slot_name = $1;
	`
	err := r.pool.QueryRow(ctx, slotQuery, slotName).Scan(&active, &walStatus, &restartLSN)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			report.NeedsResync = true
			report.Reason = fmt.Sprintf("Replication slot '%s' does not exist on primary", slotName)
			return report, nil
		}
		return nil, fmt.Errorf("query slot %s: %w", slotName, err)
	}

	report.SlotActive = active
	report.WALStatus = walStatus

	// Check if slot WAL status is lost
	if walStatus == "lost" {
		report.NeedsResync = true
		report.Reason = fmt.Sprintf("Replication slot '%s' WAL status is 'lost': primary recycled WAL segments past max_slot_wal_keep_size", slotName)
		return report, nil
	}

	// 2. Fetch primary LSN
	var primaryLSN string
	if err := r.pool.QueryRow(ctx, "SELECT pg_current_wal_lsn()::text;").Scan(&primaryLSN); err != nil {
		return nil, fmt.Errorf("query primary LSN: %w", err)
	}
	report.PrimaryLSN = primaryLSN

	// 3. Inspect active streaming status
	var replayLSN string
	var lagBytes int64
	replQuery := `
		SELECT
			COALESCE(replay_lsn::text, '0/0'),
			pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn)
		FROM pg_stat_replication
		WHERE application_name = $1;
	`
	err = r.pool.QueryRow(ctx, replQuery, nodeID).Scan(&replayLSN, &lagBytes)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Replica is disconnected
			report.ReplicaReplayLSN = restartLSN
			var byteDiff int64
			_ = r.pool.QueryRow(ctx, "SELECT pg_wal_lsn_diff($1, $2);", primaryLSN, restartLSN).Scan(&byteDiff)
			report.LagBytes = byteDiff

			if !active {
				report.Reason = fmt.Sprintf("Replica '%s' is disconnected from primary. Slot is inactive.", nodeID)
			}
			return report, nil
		}
		return nil, fmt.Errorf("query replication lag for %s: %w", nodeID, err)
	}

	report.ReplicaReplayLSN = replayLSN
	report.LagBytes = lagBytes
	report.NeedsResync = false
	report.Reason = "Replication is streaming normally"

	return report, nil
}
