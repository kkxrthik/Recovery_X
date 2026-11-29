package monitoring

import (
	"time"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/wal"
)

// NodeMetrics encapsulates comprehensive metrics collected from a PostgreSQL node.
type NodeMetrics struct {
	NodeID                   string                 `json:"node_id"`
	ClusterID                string                 `json:"cluster_id"`
	Host                     string                 `json:"host"`
	Port                     int                    `json:"port"`
	Role                     string                 `json:"role"` // primary, replica
	IsAvailable              bool                   `json:"is_available"`
	ConnectionStatus         string                 `json:"connection_status"` // connected, degraded, disconnected
	ConnectionLatencyMs      float64                `json:"connection_latency_ms"`
	LastSuccessfulCheck      time.Time              `json:"last_successful_check"`
	ActiveConnections        int                    `json:"active_connections"`
	IdleConnections          int                    `json:"idle_connections"`
	IdleInTxConnections      int                    `json:"idle_in_tx_connections"`
	WaitingConnections       int                    `json:"waiting_connections"`
	TotalConnections         int                    `json:"total_connections"`
	MaxConnections           int                    `json:"max_connections"`
	ConnectionUtilizationPct float64                `json:"connection_utilization_pct"`
	CPUUtilizationPct        float64                `json:"cpu_utilization_pct"`
	MemoryUsedBytes          int64                  `json:"memory_used_bytes"`
	SharedBuffersBytes       int64                  `json:"shared_buffers_bytes"`
	TransactionsCommitted    int64                  `json:"transactions_committed"`
	TransactionsRolledBack   int64                  `json:"transactions_rolled_back"`
	BlocksRead               int64                  `json:"blocks_read"`
	BlocksHit                int64                  `json:"blocks_hit"`
	CacheHitRatio            float64                `json:"cache_hit_ratio"`
	TuplesReturned           int64                  `json:"tuples_returned"`
	TuplesFetched            int64                  `json:"tuples_fetched"`
	TuplesInserted           int64                  `json:"tuples_inserted"`
	TuplesUpdated            int64                  `json:"tuples_updated"`
	TuplesDeleted            int64                  `json:"tuples_deleted"`
	CurrentLSN               string                 `json:"current_lsn"`
	ReplayLSN                string                 `json:"replay_lsn,omitempty"`
	ReplayLagBytes           int64                  `json:"replay_lag_bytes,omitempty"`
	ReplayLagDuration        time.Duration          `json:"replay_lag_duration,omitempty"`
	SyncState                string                 `json:"sync_state,omitempty"` // sync, async, potential, quorum
	ReplicationState         string                 `json:"replication_state,omitempty"` // streaming, catching_up, disconnected
	WALArchiving             *wal.ArchiveCompleteness `json:"wal_archiving,omitempty"`
	LatestBackup             *backup.BackupMetadata `json:"latest_backup,omitempty"`
	CheckedAt                time.Time              `json:"checked_at"`
	ErrorMessage             string                 `json:"error_message,omitempty"`
}

// ClusterHealth summarizes high-level health and topology state.
type ClusterHealth struct {
	ClusterID            string                   `json:"cluster_id"`
	Status               string                   `json:"status"` // healthy, degraded, critical
	PrimaryNodeID        string                   `json:"primary_node_id"`
	TotalNodes           int                      `json:"total_nodes"`
	HealthyNodes         int                      `json:"healthy_nodes"`
	ReplicationHealthy   bool                     `json:"replication_healthy"`
	MaxReplicationLagBytes int64                  `json:"max_replication_lag_bytes"`
	MaxReplicationLagDuration time.Duration       `json:"max_replication_lag_duration"`
	ArchiveHealthy       bool                     `json:"archive_healthy"`
	ActiveAlerts         []string                 `json:"active_alerts"`
	CheckedAt            time.Time                `json:"checked_at"`
}

// NodeHealthSummary represents the response for GET /api/nodes/{id}/health.
type NodeHealthSummary struct {
	NodeID                   string        `json:"node_id"`
	Role                     string        `json:"role"`
	IsHealthy                bool          `json:"is_healthy"`
	Status                   string        `json:"status"`
	LatencyMs                float64       `json:"latency_ms"`
	ActiveConnections        int           `json:"active_connections"`
	ConnectionUtilizationPct float64       `json:"connection_utilization_pct"`
	CPUUtilizationPct        float64       `json:"cpu_utilization_pct"`
	MemoryUsedBytes          int64         `json:"memory_used_bytes"`
	CacheHitRatio            float64       `json:"cache_hit_ratio"`
	LastSuccessfulCheck      time.Time     `json:"last_successful_check"`
	Message                  string        `json:"message"`
	CheckedAt                time.Time     `json:"checked_at"`
}

// NodeReplicationMetrics represents the response for GET /api/nodes/{id}/replication.
type NodeReplicationMetrics struct {
	NodeID               string        `json:"node_id"`
	Role                 string        `json:"role"`
	SyncState            string        `json:"sync_state"`
	Streaming            bool          `json:"streaming"`
	PrimaryLSN           string        `json:"primary_lsn"`
	ReplayLSN            string        `json:"replay_lsn"`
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

// NodeWALMetrics represents the response for GET /api/nodes/{id}/wal.
type NodeWALMetrics struct {
	NodeID                   string                  `json:"node_id"`
	Role                     string                  `json:"role"`
	TimelineID               int                     `json:"timeline_id"`
	CurrentLSN               string                  `json:"current_lsn"`
	InsertLSN                string                  `json:"insert_lsn,omitempty"`
	ReceiveLSN               string                  `json:"receive_lsn,omitempty"`
	ReplayLSN                string                  `json:"replay_lsn,omitempty"`
	CurrentWALFile           string                  `json:"current_wal_file"`
	WALGenerationRateSec     float64                 `json:"wal_generation_rate_bytes_sec"`
	ArchiveCompleteness      *wal.ArchiveCompleteness `json:"archive_completeness,omitempty"`
	Semantics                wal.WALSemanticsContext `json:"semantics"`
	CheckedAt                time.Time               `json:"checked_at"`
}

// ClusterOverview represents the response for GET /api/clusters.
type ClusterOverview struct {
	ID                   string         `json:"id"`
	Name                 string         `json:"name"`
	Status               string         `json:"status"` // healthy, degraded, critical
	NodesCount           int            `json:"nodes_count"`
	PrimaryHost          string         `json:"primary_host"`
	PrimaryPort          int            `json:"primary_port"`
	ReplicationState     string         `json:"replication_state"`
	BackupStatus         string         `json:"backup_status"`
	ArchiveStatus        string         `json:"archive_status"`
	LastCheck            time.Time      `json:"last_check"`
}

// BackupOverview represents the response for GET /api/backups.
type BackupOverview struct {
	Backups      []*backup.BackupMetadata `json:"backups"`
	Count        int                      `json:"count"`
	LatestBackup *backup.BackupMetadata   `json:"latest_backup,omitempty"`
	ArchiveState *wal.ArchiveCompleteness `json:"archive_state,omitempty"`
	CheckedAt    time.Time                `json:"checked_at"`
}
