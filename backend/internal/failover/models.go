package failover

import (
	"time"

	"github.com/google/uuid"
	"github.com/recoverx/recoverx/internal/detection"
)

// ─── Failover State Machine ───────────────────────────────────────────────────

// State defines every phase in the failover lifecycle.
type State string

const (
	StateInitiated                State = "INITIATED"
	StateFailureConfirmed         State = "FAILURE_CONFIRMED"
	StateFencingInProgress        State = "FENCING_IN_PROGRESS"
	StateFencingVerified          State = "FENCING_VERIFIED"
	StateReplicaSelected          State = "REPLICA_SELECTED"
	StatePromotionInProgress      State = "PROMOTION_IN_PROGRESS"
	StatePromotionVerified        State = "PROMOTION_VERIFIED"
	StateCompleted                State = "COMPLETED"
	StateFailed                   State = "FAILED"
	StateManualInterventionRequired State = "MANUAL_INTERVENTION_REQUIRED"
)

// TriggerType indicates whether the failover was automatic or manually requested.
type TriggerType string

const (
	TriggerAutomatic TriggerType = "automatic"
	TriggerManual    TriggerType = "manual"
)

// DataLossEstimate categorises potential data loss.
type DataLossEstimate string

const (
	DataLossZero      DataLossEstimate = "zero"
	DataLossMinimal   DataLossEstimate = "minimal"
	DataLossPotential DataLossEstimate = "potential"
	DataLossUnknown   DataLossEstimate = "unknown"
)

// ─── Top-Level Failover Event ─────────────────────────────────────────────────

// Event is the durable, top-level record for a single failover operation.
type Event struct {
	ID            uuid.UUID `json:"id"`
	ClusterID     string    `json:"cluster_id"`
	State         State     `json:"state"`
	TriggerType   TriggerType `json:"trigger_type"`
	TriggerReason string    `json:"trigger_reason,omitempty"`

	// Nodes involved
	OldPrimaryID string `json:"old_primary_id"`
	NewPrimaryID string `json:"new_primary_id,omitempty"`

	// Classification from failure detector
	FailureClassification string `json:"failure_classification,omitempty"`
	InitiatedBy           string `json:"initiated_by"`

	// Phase timestamps
	InitiatedAt          time.Time  `json:"initiated_at"`
	FailureConfirmedAt   *time.Time `json:"failure_confirmed_at,omitempty"`
	FencingStartedAt     *time.Time `json:"fencing_started_at,omitempty"`
	FencingVerifiedAt    *time.Time `json:"fencing_verified_at,omitempty"`
	ReplicaSelectedAt    *time.Time `json:"replica_selected_at,omitempty"`
	PromotionStartedAt   *time.Time `json:"promotion_started_at,omitempty"`
	PromotionVerifiedAt  *time.Time `json:"promotion_verified_at,omitempty"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`

	// Data-loss evidence
	OldPrimaryLSN         string           `json:"old_primary_lsn,omitempty"`
	SelectedReplicaLSN    string           `json:"selected_replica_lsn,omitempty"`
	ReplicationLagBytes   int64            `json:"replication_lag_bytes"`
	ReplicationLagMs      int64            `json:"replication_lag_ms"`
	PotentialDataLoss     DataLossEstimate `json:"potential_data_loss"`
	ObservedRecoveryLSN   string           `json:"observed_recovery_lsn,omitempty"`
	TotalDurationMs       int64            `json:"total_duration_ms"`

	// Error info
	ErrorMessage string `json:"error_message,omitempty"`

	// Nested detail from DB
	Transitions []Transition         `json:"transitions,omitempty"`
	Candidates  []ReplicaCandidate   `json:"candidates,omitempty"`
}

// Transition records each individual state change with evidence.
type Transition struct {
	ID             uuid.UUID      `json:"id"`
	FailoverID     uuid.UUID      `json:"failover_id"`
	FromState      State          `json:"from_state"`
	ToState        State          `json:"to_state"`
	Message        string         `json:"message"`
	Details        map[string]any `json:"details,omitempty"`
	TransitionedAt time.Time      `json:"transitioned_at"`
}

// ReplicaCandidate is the ranked assessment for a single replica during failover.
type ReplicaCandidate struct {
	ID               uuid.UUID                `json:"id"`
	FailoverID       uuid.UUID                `json:"failover_id"`
	NodeID           string                   `json:"node_id"`
	SyncState        string                   `json:"sync_state"`
	IsStreaming      bool                     `json:"is_streaming"`
	ReplayLSN        string                   `json:"replay_lsn"`
	LagBytes         int64                    `json:"lag_bytes"`
	LagDurationMs    int64                    `json:"lag_duration_ms"`
	EligibilityScore float64                  `json:"eligibility_score"`
	IsEligible       bool                     `json:"is_eligible"`
	IsSelected       bool                     `json:"is_selected"`
	DataLossRisk     detection.DataLossRisk   `json:"data_loss_risk"`
	AssessmentReason string                   `json:"assessment_reason"`
	EvaluatedAt      time.Time                `json:"evaluated_at"`
}

// ClusterPrimary tracks the current authoritative primary for a cluster.
type ClusterPrimary struct {
	ClusterID    string     `json:"cluster_id"`
	PrimaryNodeID string    `json:"primary_node_id"`
	PrimaryHost  string     `json:"primary_host"`
	PrimaryPort  int        `json:"primary_port"`
	PromotedAt   time.Time  `json:"promoted_at"`
	FailoverID   *uuid.UUID `json:"failover_id,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ─── API Request / Response shapes ───────────────────────────────────────────

// ManualFailoverRequest is the payload for POST /api/clusters/{id}/failover.
type ManualFailoverRequest struct {
	TargetReplicaID string `json:"target_replica_id,omitempty"` // optional; auto-select if empty
	Reason          string `json:"reason"`
	Confirm         bool   `json:"confirm"` // must be true or request is rejected
}

// TopologyResponse is returned by GET /api/clusters/{id}/topology.
type TopologyResponse struct {
	ClusterID string              `json:"cluster_id"`
	Primary   *NodeInfo           `json:"primary"`
	Replicas  []*NodeInfo         `json:"replicas"`
	UpdatedAt time.Time           `json:"updated_at"`
}

// NodeInfo is a lightweight node descriptor for topology responses.
type NodeInfo struct {
	NodeID    string `json:"node_id"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Role      string `json:"role"`
	State     string `json:"state"`
	SyncState string `json:"sync_state,omitempty"`
}
