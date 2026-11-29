package recovery

import (
	"time"

	"github.com/google/uuid"
	"github.com/recoverx/recoverx/internal/consistency"
)

// State defines every persistent phase of the Recovery Orchestration Engine.
type State string

const (
	StateRecoveryRequested          State = "RECOVERY_REQUESTED"
	StateValidating                 State = "VALIDATING"
	StateBackupCheck                State = "BACKUP_CHECK"
	StateRestoreInProgress          State = "RESTORE_IN_PROGRESS"
	StateWALReplayInProgress        State = "WAL_REPLAY_IN_PROGRESS"
	StateDatabaseStarting           State = "DATABASE_STARTING"
	StateReplicationConfiguring     State = "REPLICATION_CONFIGURING"
	StateConsistencyCheck           State = "CONSISTENCY_CHECK"
	StateCompleted                  State = "COMPLETED"
	StateFailed                     State = "FAILED"
	StateManualInterventionRequired State = "MANUAL_INTERVENTION_REQUIRED"
)

// RecoveryType classifies the recovery workflow being executed.
type RecoveryType string

const (
	TypeOldPrimaryRejoin RecoveryType = "old_primary_rejoin"
	TypeReplicaRebuild   RecoveryType = "replica_rebuild"
	TypeBackupRestore    RecoveryType = "backup_restore"
	TypePITR             RecoveryType = "pitr"
)

// Operation is the top-level durable record for a recovery workflow + RTO/RPO metrics.
type Operation struct {
	ID                uuid.UUID      `json:"id"`
	ClusterID         string         `json:"cluster_id"`
	RecoveryType      RecoveryType   `json:"recovery_type"`
	TargetNodeID      string         `json:"target_node_id"`
	SourcePrimaryID   string         `json:"source_primary_id,omitempty"`
	State             State          `json:"state"`
	Checkpoint        map[string]any `json:"checkpoint"`
	RetryCount        int            `json:"retry_count"`
	MaxRetries        int            `json:"max_retries"`
	RequestedBy       string         `json:"requested_by"`
	ApprovalConfirmed bool           `json:"approval_confirmed"`
	IsolatedTarget    bool           `json:"isolated_target"`
	IsolatedPort      int            `json:"isolated_port,omitempty"`
	IsolatedContainer string         `json:"isolated_container,omitempty"`

	// RTO & RPO metrics (Part E)
	RecoveryStartTime          time.Time  `json:"recovery_start_time"`
	RecoveryCompletionTime     *time.Time `json:"recovery_completion_time,omitempty"`
	ActualRTOMs                int64      `json:"actual_rto_ms"`
	RequestedRecoveryTimestamp *time.Time `json:"requested_recovery_timestamp,omitempty"`
	LatestRecoverableLSN       string     `json:"latest_recoverable_lsn,omitempty"`
	PotentialDataLossExposure  string     `json:"potential_data_loss_exposure"`
	VerifiedRecoveryPoint      string     `json:"verified_recovery_point,omitempty"`
	BackupID                   string     `json:"backup_id,omitempty"`
	BackupAgeSeconds           int64      `json:"backup_age_seconds"`

	VerificationSummary *consistency.ConsistencyReport `json:"verification_summary,omitempty"`
	ErrorMessage        string                         `json:"error_message,omitempty"`
	UpdatedAt           time.Time                      `json:"updated_at"`

	Transitions []Transition `json:"transitions,omitempty"`
}

// Transition captures a single state transition with timeline metadata.
type Transition struct {
	ID             uuid.UUID      `json:"id"`
	RecoveryID     uuid.UUID      `json:"recovery_id"`
	FromState      State          `json:"from_state"`
	ToState        State          `json:"to_state"`
	Message        string         `json:"message"`
	Details        map[string]any `json:"details,omitempty"`
	TransitionedAt time.Time      `json:"transitioned_at"`
}

// RecoveryRequest is the payload for POST /api/clusters/{id}/recovery.
type RecoveryRequest struct {
	RecoveryType      RecoveryType `json:"recovery_type"`
	TargetNodeID      string       `json:"target_node_id"`
	BackupID          string       `json:"backup_id,omitempty"`
	RequiredTables    []string     `json:"required_tables,omitempty"`
	Confirm           bool         `json:"confirm"`
	ForceBaseBackup   bool         `json:"force_base_backup,omitempty"`
	Reason            string       `json:"reason,omitempty"`
}
