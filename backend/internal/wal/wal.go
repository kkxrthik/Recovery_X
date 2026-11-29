package wal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Standard PostgreSQL WAL constants.
const (
	DefaultWALSegmentSize uint64 = 16 * 1024 * 1024 // 16 MB standard segment size
	XLogPageSize          uint64 = 8192             // 8 KB WAL page
	XLogRecordHeaderSize  uint64 = 24               // 24 bytes standard header
)

var (
	ErrInvalidLSN   = errors.New("invalid LSN format")
	ErrNilPool      = errors.New("database pool is nil")
	ErrNodeNotFound = errors.New("node not found")
)

// LSN represents a PostgreSQL Log Sequence Number (64-bit integer).
type LSN uint64

// ParseLSN parses a PostgreSQL LSN string formatted as "X/Y" (hexadecimal).
func ParseLSN(s string) (LSN, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0/0" {
		return 0, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return 0, fmt.Errorf("%w: expected X/Y got %q", ErrInvalidLSN, s)
	}

	high, err := strconv.ParseUint(parts[0], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid high segment %q: %v", ErrInvalidLSN, parts[0], err)
	}
	low, err := strconv.ParseUint(parts[1], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid low offset %q: %v", ErrInvalidLSN, parts[1], err)
	}

	return LSN((high << 32) | low), nil
}

// String formats the LSN as PostgreSQL "X/Y" uppercase hex string.
func (l LSN) String() string {
	high := uint32(l >> 32)
	low := uint32(l & 0xFFFFFFFF)
	return fmt.Sprintf("%X/%X", high, low)
}

// Diff returns the byte difference between this LSN and an earlier LSN (l - other).
func (l LSN) Diff(other LSN) int64 {
	return int64(l) - int64(other)
}

// SegmentNumber returns the 0-indexed WAL segment number for this LSN.
func (l LSN) SegmentNumber(segSize uint64) uint64 {
	if segSize == 0 {
		segSize = DefaultWALSegmentSize
	}
	return uint64(l) / segSize
}

// SegmentOffset returns the byte offset within the current WAL segment.
func (l LSN) SegmentOffset(segSize uint64) uint64 {
	if segSize == 0 {
		segSize = DefaultWALSegmentSize
	}
	return uint64(l) % segSize
}

// WALFileName generates the standard 24-character PostgreSQL WAL file name.
func (l LSN) WALFileName(timelineID uint32, segSize uint64) string {
	seg := l.SegmentNumber(segSize)
	return fmt.Sprintf("%08X%016X", timelineID, seg)
}

// WALSemanticsContext provides explanation and adjustment factors for raw WAL byte counts.
type WALSemanticsContext struct {
	FullPageWritesEnabled bool    `json:"full_page_writes_enabled"`
	CompressionAlgorithm  string  `json:"compression_algorithm"`
	EstimatedFPIOverhead  float64 `json:"estimated_fpi_overhead_pct"`
	RecordFramingOverhead float64 `json:"record_framing_overhead_pct"`
	Explanation           string  `json:"explanation"`
}

// DefaultWALSemantics returns typical PostgreSQL 15 WAL overhead factors.
func DefaultWALSemantics() WALSemanticsContext {
	return WALSemanticsContext{
		FullPageWritesEnabled: true,
		CompressionAlgorithm:  "lz4",
		EstimatedFPIOverhead:  35.0, // Typically 30-50% of WAL after checkpoints is Full Page Images
		RecordFramingOverhead: 8.5,  // Record headers (24B), page headers (24B/8KB), and 8-byte alignment
		Explanation: "WAL distance reflects binary write-ahead log volume, which includes full-page images (FPIs), " +
			"XLogRecord headers, 8-byte MAXALIGN padding, non-transaction checkpoints, and aborted transaction logs. " +
			"It does not directly represent user table data size or transaction counts.",
	}
}

// WALPosition holds position indicators for a specific node.
type WALPosition struct {
	NodeID          string    `json:"node_id"`
	Role            string    `json:"role"`
	TimelineID      int       `json:"timeline_id"`
	CurrentLSN      string    `json:"current_lsn"`
	InsertLSN       string    `json:"insert_lsn,omitempty"`
	ReceiveLSN      string    `json:"receive_lsn,omitempty"`
	ReplayLSN       string    `json:"replay_lsn,omitempty"`
	LastReplayTime  time.Time `json:"last_replay_time,omitempty"`
	ReplayPaused    bool      `json:"replay_paused"`
	CurrentWALFile  string    `json:"current_wal_file"`
	CheckedAt       time.Time `json:"checked_at"`
}

// ReplicaComparison tracks how a replica is keeping up relative to the primary.
type ReplicaComparison struct {
	ReplicaID            string        `json:"replica_id"`
	ApplicationName      string        `json:"application_name"`
	ClientAddr           string        `json:"client_addr"`
	SyncState            string        `json:"sync_state"` // sync, async, potential, quorum
	Streaming            bool          `json:"streaming"`
	PrimaryLSN           string        `json:"primary_lsn"`
	SentLSN              string        `json:"sent_lsn"`
	WriteLSN             string        `json:"write_lsn"`
	FlushLSN             string        `json:"flush_lsn"`
	ReplayLSN            string        `json:"replay_lsn"`
	WriteLagBytes        int64         `json:"write_lag_bytes"`
	FlushLagBytes        int64         `json:"flush_lag_bytes"`
	ReplayLagBytes       int64         `json:"replay_lag_bytes"`
	ReplayLagDuration    time.Duration `json:"replay_lag_duration"`
	ReplayRateBytesSec   float64       `json:"replay_rate_bytes_sec"`
	EstimatedCatchupETA  time.Duration `json:"estimated_catchup_eta"`
	IsStale              bool          `json:"is_stale"`
	StalenessReason      string        `json:"staleness_reason,omitempty"`
	Interrupted          bool          `json:"interrupted"`
	InterruptionReason   string        `json:"interruption_reason,omitempty"`
	CheckedAt            time.Time     `json:"checked_at"`
}

// ArchiveCompleteness tracks WAL archiving integrity and sequence continuity.
type ArchiveCompleteness struct {
	ArchivedCount    int64     `json:"archived_count"`
	LastArchivedWAL  string    `json:"last_archived_wal"`
	LastArchivedTime time.Time `json:"last_archived_time"`
	FailedCount      int64     `json:"failed_count"`
	LastFailedWAL    string    `json:"last_failed_wal"`
	LastFailedTime   time.Time `json:"last_failed_time"`
	PendingSegments  int64     `json:"pending_segments"`
	CurrentWALFile   string    `json:"current_wal_file"`
	IsArchiveCurrent bool      `json:"is_archive_current"`
	Healthy          bool      `json:"healthy"`
	CheckedAt        time.Time `json:"checked_at"`
}

// WALIntelligenceReport aggregates full cluster WAL monitoring and analytics.
type WALIntelligenceReport struct {
	ClusterID            string              `json:"cluster_id"`
	PrimaryPosition      *WALPosition        `json:"primary_position"`
	Replicas             []*ReplicaComparison `json:"replicas"`
	ArchiveCompleteness  *ArchiveCompleteness `json:"archive_completeness"`
	WALGenerationRateSec float64             `json:"wal_generation_rate_bytes_sec"`
	Semantics            WALSemanticsContext `json:"semantics"`
	CheckedAt            time.Time           `json:"checked_at"`
}

// PositionSample tracks timestamped positions for rate calculation.
type PositionSample struct {
	Timestamp time.Time
	LSN       LSN
}

// WALIntelligence defines the interface for WAL-aware cluster monitoring.
type WALIntelligence interface {
	GetPrimaryPosition(ctx context.Context) (*WALPosition, error)
	GetReplicaPositions(ctx context.Context) ([]*ReplicaComparison, error)
	GetArchiveCompleteness(ctx context.Context) (*ArchiveCompleteness, error)
	GetFullReport(ctx context.Context) (*WALIntelligenceReport, error)
	RecordSample(nodeID string, lsn LSN, t time.Time)
}

// Config controls thresholds for WAL intelligence evaluations.
type Config struct {
	StalenessLagBytes     int64         // Lag in bytes before replica is flagged stale (default: 64MB)
	StalenessLagDuration  time.Duration // Lag duration before replica is flagged stale (default: 30s)
	InterruptionTimeout   time.Duration // Time with no WAL progression considered interruption (default: 60s)
	SegmentSize           uint64        // WAL segment size (default: 16MB)
}

// DefaultConfig provides production-ready thresholds.
func DefaultConfig() Config {
	return Config{
		StalenessLagBytes:    64 * 1024 * 1024, // 64 MB
		StalenessLagDuration: 30 * time.Second,
		InterruptionTimeout:  60 * time.Second,
		SegmentSize:          DefaultWALSegmentSize,
	}
}

type walIntelligence struct {
	pool      *pgxpool.Pool
	cfg       Config
	mu        sync.RWMutex
	samples   map[string][]PositionSample // nodeID -> rolling samples
	semantics WALSemanticsContext
}

// New creates a new WALIntelligence service.
func New(pool *pgxpool.Pool, cfg *Config) WALIntelligence {
	c := DefaultConfig()
	if cfg != nil {
		if cfg.StalenessLagBytes > 0 {
			c.StalenessLagBytes = cfg.StalenessLagBytes
		}
		if cfg.StalenessLagDuration > 0 {
			c.StalenessLagDuration = cfg.StalenessLagDuration
		}
		if cfg.InterruptionTimeout > 0 {
			c.InterruptionTimeout = cfg.InterruptionTimeout
		}
		if cfg.SegmentSize > 0 {
			c.SegmentSize = cfg.SegmentSize
		}
	}

	return &walIntelligence{
		pool:      pool,
		cfg:       c,
		samples:   make(map[string][]PositionSample),
		semantics: DefaultWALSemantics(),
	}
}

// RecordSample records a time-stamped LSN sample to compute rolling rates.
func (w *walIntelligence) RecordSample(nodeID string, lsn LSN, t time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	history := w.samples[nodeID]
	// Retain only samples from the last 5 minutes (max 60 samples at 5s interval)
	cutoff := t.Add(-5 * time.Minute)
	var filtered []PositionSample
	for _, s := range history {
		if s.Timestamp.After(cutoff) {
			filtered = append(filtered, s)
		}
	}
	filtered = append(filtered, PositionSample{Timestamp: t, LSN: lsn})
	w.samples[nodeID] = filtered
}

// calculateRate computes the byte rate per second across recorded samples.
func (w *walIntelligence) calculateRate(nodeID string) float64 {
	w.mu.RLock()
	defer w.mu.RUnlock()

	samples := w.samples[nodeID]
	if len(samples) < 2 {
		return 0.0
	}

	first := samples[0]
	last := samples[len(samples)-1]
	duration := last.Timestamp.Sub(first.Timestamp).Seconds()
	if duration <= 0 {
		return 0.0
	}

	byteDiff := last.LSN.Diff(first.LSN)
	if byteDiff < 0 {
		return 0.0
	}

	return float64(byteDiff) / duration
}

// GetPrimaryPosition queries live primary WAL state.
func (w *walIntelligence) GetPrimaryPosition(ctx context.Context) (*WALPosition, error) {
	if w.pool == nil {
		return nil, ErrNilPool
	}

	query := `
		SELECT
			CASE WHEN pg_is_in_recovery() THEN 'replica' ELSE 'primary' END AS role,
			COALESCE(timeline_id, 1) AS timeline_id,
			COALESCE(pg_current_wal_lsn()::text, '0/0') AS current_lsn,
			COALESCE(pg_current_wal_insert_lsn()::text, '0/0') AS insert_lsn,
			COALESCE(pg_walfile_name(pg_current_wal_lsn()), '') AS current_wal_file
		FROM pg_control_checkpoint();
	`

	var role, currentLSN, insertLSN, currentWALFile string
	var timelineID int

	err := w.pool.QueryRow(ctx, query).Scan(&role, &timelineID, &currentLSN, &insertLSN, &currentWALFile)
	if err != nil {
		// Fallback for standbys or limited permissions
		fallbackQuery := `SELECT pg_is_in_recovery();`
		var inRecovery bool
		if fErr := w.pool.QueryRow(ctx, fallbackQuery).Scan(&inRecovery); fErr == nil && inRecovery {
			return w.getStandbyPosition(ctx)
		}
		return nil, fmt.Errorf("query primary WAL position: %w", err)
	}

	now := time.Now().UTC()
	pos := &WALPosition{
		NodeID:         "postgres-primary",
		Role:           role,
		TimelineID:     timelineID,
		CurrentLSN:     currentLSN,
		InsertLSN:      insertLSN,
		CurrentWALFile: currentWALFile,
		CheckedAt:      now,
	}

	if parsed, err := ParseLSN(currentLSN); err == nil {
		w.RecordSample("postgres-primary", parsed, now)
	}

	return pos, nil
}

// getStandbyPosition queries WAL position when connected to a standby/replica node.
func (w *walIntelligence) getStandbyPosition(ctx context.Context) (*WALPosition, error) {
	query := `
		SELECT
			COALESCE(pg_last_wal_receive_lsn()::text, '0/0') AS receive_lsn,
			COALESCE(pg_last_wal_replay_lsn()::text, '0/0') AS replay_lsn,
			COALESCE(pg_last_xact_replay_timestamp(), '1970-01-01'::timestamptz) AS last_replay_time,
			pg_is_wal_replay_paused() AS replay_paused
	`
	var receiveLSN, replayLSN string
	var lastReplayTime time.Time
	var replayPaused bool

	err := w.pool.QueryRow(ctx, query).Scan(&receiveLSN, &replayLSN, &lastReplayTime, &replayPaused)
	if err != nil {
		return nil, fmt.Errorf("query standby WAL position: %w", err)
	}

	now := time.Now().UTC()
	pos := &WALPosition{
		NodeID:         "standby-node",
		Role:           "replica",
		TimelineID:     1,
		ReceiveLSN:     receiveLSN,
		ReplayLSN:      replayLSN,
		LastReplayTime: lastReplayTime,
		ReplayPaused:   replayPaused,
		CheckedAt:      now,
	}

	if parsed, err := ParseLSN(replayLSN); err == nil {
		w.RecordSample("standby-node", parsed, now)
	}

	return pos, nil
}

// GetReplicaPositions inspects pg_stat_replication on the primary.
func (w *walIntelligence) GetReplicaPositions(ctx context.Context) ([]*ReplicaComparison, error) {
	if w.pool == nil {
		return nil, ErrNilPool
	}

	query := `
		SELECT
			COALESCE(application_name, client_addr::text, 'unknown') AS replica_id,
			COALESCE(application_name, '') AS application_name,
			COALESCE(client_addr::text, '') AS client_addr,
			COALESCE(sync_state, 'async') AS sync_state,
			(state = 'streaming') AS streaming,
			COALESCE(pg_current_wal_lsn()::text, '0/0') AS primary_lsn,
			COALESCE(sent_lsn::text, '0/0') AS sent_lsn,
			COALESCE(write_lsn::text, '0/0') AS write_lsn,
			COALESCE(flush_lsn::text, '0/0') AS flush_lsn,
			COALESCE(replay_lsn::text, '0/0') AS replay_lsn,
			COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), write_lsn)::bigint, 0) AS write_lag_bytes,
			COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), flush_lsn)::bigint, 0) AS flush_lag_bytes,
			COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn)::bigint, 0) AS replay_lag_bytes,
			COALESCE(EXTRACT(EPOCH FROM replay_lag)::numeric, 0) AS replay_lag_sec
		FROM pg_stat_replication;
	`

	rows, err := w.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query pg_stat_replication: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	var replicas []*ReplicaComparison

	for rows.Next() {
		var replicaID, appName, clientAddr, syncState, primLSN, sentLSN, writeLSN, flushLSN, replayLSN string
		var streaming bool
		var writeLag, flushLag, replayLag int64
		var replayLagSec float64

		if err := rows.Scan(
			&replicaID, &appName, &clientAddr, &syncState, &streaming,
			&primLSN, &sentLSN, &writeLSN, &flushLSN, &replayLSN,
			&writeLag, &flushLag, &replayLag, &replayLagSec,
		); err != nil {
			return nil, fmt.Errorf("scan replica position: %w", err)
		}

		// Record sample for replay rate
		if parsed, err := ParseLSN(replayLSN); err == nil {
			w.RecordSample(replicaID, parsed, now)
		}

		replayRate := w.calculateRate(replicaID)

		var catchupETA time.Duration
		if replayLag > 0 && replayRate > 0 {
			etaSec := float64(replayLag) / replayRate
			if etaSec > 0 && etaSec < 86400*30 { // Cap at 30 days
				catchupETA = time.Duration(etaSec * float64(time.Second))
			}
		}

		// Evaluate staleness
		lagDuration := time.Duration(replayLagSec * float64(time.Second))
		isStale := false
		var stalenessReason string

		if replayLag >= w.cfg.StalenessLagBytes {
			isStale = true
			stalenessReason = fmt.Sprintf("Replay byte lag (%d MB) exceeds threshold (%d MB)",
				replayLag/(1024*1024), w.cfg.StalenessLagBytes/(1024*1024))
		} else if lagDuration >= w.cfg.StalenessLagDuration && replayLag > 0 {
			isStale = true
			stalenessReason = fmt.Sprintf("Replay duration lag (%v) exceeds threshold (%v)",
				lagDuration.Round(time.Second), w.cfg.StalenessLagDuration)
		}

		// Evaluate interruption
		interrupted := !streaming
		var interruptionReason string
		if !streaming {
			interruptionReason = "Replication state is not streaming"
		}

		replicas = append(replicas, &ReplicaComparison{
			ReplicaID:           replicaID,
			ApplicationName:     appName,
			ClientAddr:          clientAddr,
			SyncState:           syncState,
			Streaming:           streaming,
			PrimaryLSN:          primLSN,
			SentLSN:             sentLSN,
			WriteLSN:            writeLSN,
			FlushLSN:            flushLSN,
			ReplayLSN:           replayLSN,
			WriteLagBytes:       writeLag,
			FlushLagBytes:       flushLag,
			ReplayLagBytes:      replayLag,
			ReplayLagDuration:   lagDuration,
			ReplayRateBytesSec:  replayRate,
			EstimatedCatchupETA: catchupETA,
			IsStale:             isStale,
			StalenessReason:     stalenessReason,
			Interrupted:         interrupted,
			InterruptionReason:  interruptionReason,
			CheckedAt:           now,
		})
	}

	return replicas, nil
}

// GetArchiveCompleteness queries pg_stat_archiver and compares current segment.
func (w *walIntelligence) GetArchiveCompleteness(ctx context.Context) (*ArchiveCompleteness, error) {
	if w.pool == nil {
		return nil, ErrNilPool
	}

	query := `
		SELECT
			archived_count,
			COALESCE(last_archived_wal, ''),
			COALESCE(last_archived_time, '1970-01-01'::timestamptz),
			failed_count,
			COALESCE(last_failed_wal, ''),
			COALESCE(last_failed_time, '1970-01-01'::timestamptz),
			COALESCE(pg_walfile_name(pg_current_wal_lsn()), '') AS current_wal
		FROM pg_stat_archiver;
	`

	var archivedCount, failedCount int64
	var lastArchivedWAL, lastFailedWAL, currentWAL string
	var lastArchivedTime, lastFailedTime time.Time

	err := w.pool.QueryRow(ctx, query).Scan(
		&archivedCount, &lastArchivedWAL, &lastArchivedTime,
		&failedCount, &lastFailedWAL, &lastFailedTime, &currentWAL,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows) {
			return &ArchiveCompleteness{
				Healthy:   true,
				CheckedAt: time.Now().UTC(),
			}, nil
		}
		return nil, fmt.Errorf("query pg_stat_archiver: %w", err)
	}

	now := time.Now().UTC()
	var pendingSegments int64
	isArchiveCurrent := true

	// Calculate pending segments between last_archived_wal and current_wal
	if lastArchivedWAL != "" && currentWAL != "" && len(lastArchivedWAL) == 24 && len(currentWAL) == 24 {
		// PostgreSQL WAL filename format: 8 hex (timeline) + 16 hex (segment number)
		lastSegHex := lastArchivedWAL[8:]
		currSegHex := currentWAL[8:]
		lastSeg, err1 := strconv.ParseUint(lastSegHex, 16, 64)
		currSeg, err2 := strconv.ParseUint(currSegHex, 16, 64)
		if err1 == nil && err2 == nil && currSeg >= lastSeg {
			pendingSegments = int64(currSeg - lastSeg)
			// If more than 2 segments are pending, archiving is lagging
			if pendingSegments > 2 {
				isArchiveCurrent = false
			}
		}
	}

	healthy := failedCount == 0 && isArchiveCurrent

	return &ArchiveCompleteness{
		ArchivedCount:    archivedCount,
		LastArchivedWAL:  lastArchivedWAL,
		LastArchivedTime: lastArchivedTime,
		FailedCount:      failedCount,
		LastFailedWAL:    lastFailedWAL,
		LastFailedTime:   lastFailedTime,
		PendingSegments:  pendingSegments,
		CurrentWALFile:   currentWAL,
		IsArchiveCurrent: isArchiveCurrent,
		Healthy:          healthy,
		CheckedAt:        now,
	}, nil
}

// GetFullReport compiles all WAL-aware intelligence into a single report.
func (w *walIntelligence) GetFullReport(ctx context.Context) (*WALIntelligenceReport, error) {
	primPos, err := w.GetPrimaryPosition(ctx)
	if err != nil {
		return nil, fmt.Errorf("primary position: %w", err)
	}

	replicas, err := w.GetReplicaPositions(ctx)
	if err != nil {
		// Log or degrade gracefully if replica querying fails
		replicas = []*ReplicaComparison{}
	}

	archComp, err := w.GetArchiveCompleteness(ctx)
	if err != nil {
		archComp = &ArchiveCompleteness{Healthy: false, CheckedAt: time.Now().UTC()}
	}

	walGenRate := w.calculateRate("postgres-primary")

	return &WALIntelligenceReport{
		ClusterID:            "recoverx-cluster",
		PrimaryPosition:      primPos,
		Replicas:             replicas,
		ArchiveCompleteness:  archComp,
		WALGenerationRateSec: math.Round(walGenRate*100) / 100,
		Semantics:            w.semantics,
		CheckedAt:            time.Now().UTC(),
	}, nil
}
