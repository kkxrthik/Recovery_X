package detection

import (
	"time"

	"github.com/google/uuid"
)

// NodeState represents the official operational state of a cluster node in RecoverX.
type NodeState string

const (
	StateHealthy     NodeState = "HEALTHY"
	StateSuspected   NodeState = "SUSPECTED"
	StateUnavailable NodeState = "UNAVAILABLE"
	StateRecovering  NodeState = "RECOVERING"
	StateMaintenance NodeState = "MAINTENANCE"
)

// IsValidState validates if a given string is a recognized NodeState.
func IsValidState(s NodeState) bool {
	switch s {
	case StateHealthy, StateSuspected, StateUnavailable, StateRecovering, StateMaintenance:
		return true
	default:
		return false
	}
}

// FailureClassification identifies the nature and root cause of a detected failure.
type FailureClassification string

const (
	ClassProcessCrash       FailureClassification = "process_failure"
	ClassConnectionTimeout  FailureClassification = "connection_timeout"
	ClassTransientNetwork   FailureClassification = "transient_network"
	ClassControllerFailure  FailureClassification = "controller_failure"
	ClassEtcdFailure        FailureClassification = "etcd_failure"
	ClassNetworkPartition   FailureClassification = "network_partition"
	ClassMaintenance        FailureClassification = "maintenance"
	ClassNone               FailureClassification = "none"
)

// EventSeverity represents the criticality level of an emitted failure event.
type EventSeverity string

const (
	SeverityInfo     EventSeverity = "INFO"
	SeverityWarning  EventSeverity = "WARNING"
	SeverityCritical EventSeverity = "CRITICAL"
)

// EventType defines specific failure detection and state transition event types.
type EventType string

const (
	EventStateChanged       EventType = "state_changed"
	EventFailureDetected    EventType = "failure_detected"
	EventRecoveryDetected   EventType = "recovery_detected"
	EventMaintenanceEntered EventType = "maintenance_entered"
	EventMaintenanceExited  EventType = "maintenance_exited"
	EventPartitionDetected  EventType = "network_partition_detected"
	EventProcessCrash       EventType = "process_crash_detected"
)

// Config defines configurable parameters and thresholds for the Failure Detection Engine.
type Config struct {
	ClusterID                string        `json:"cluster_id"`
	CheckInterval            time.Duration `json:"check_interval"`
	CheckTimeout             time.Duration `json:"check_timeout"`
	SuspectThreshold         int           `json:"suspect_threshold"`          // Failures required to move HEALTHY -> SUSPECTED (default 1)
	UnavailableThreshold     int           `json:"unavailable_threshold"`      // Consecutive failures required to move SUSPECTED -> UNAVAILABLE (default 3)
	RecoverySuccessThreshold int           `json:"recovery_success_threshold"` // Consecutive successes to move RECOVERING -> HEALTHY (default 2)
	LatencyWarningThreshold  time.Duration `json:"latency_warning_threshold"`  // Latency exceeding this triggers warning (default 500ms)
}

// DefaultConfig provides sensible, production-tested default detection thresholds.
func DefaultConfig() Config {
	return Config{
		ClusterID:                "recoverx-default",
		CheckInterval:            3 * time.Second,
		CheckTimeout:             2 * time.Second,
		SuspectThreshold:         1,
		UnavailableThreshold:     3,
		RecoverySuccessThreshold: 2,
		LatencyWarningThreshold:  500 * time.Millisecond,
	}
}

// FailureEvent captures a single state transition, failure detection, or recovery occurrence.
type FailureEvent struct {
	ID                  uuid.UUID             `json:"id"`
	ClusterID           string                `json:"cluster_id"`
	NodeID              string                `json:"node_id"`
	EventType           EventType             `json:"event_type"`
	Severity            EventSeverity         `json:"severity"`
	Classification      FailureClassification `json:"classification"`
	FromState           NodeState             `json:"from_state"`
	ToState             NodeState             `json:"to_state"`
	ConsecutiveFailures int                   `json:"consecutive_failures"`
	Message             string                `json:"message"`
	Details             map[string]any        `json:"details,omitempty"`
	OccurredAt          time.Time             `json:"occurred_at"`
}

// NodeStateInfo represents the full state machine and telemetry profile for a single node.
type NodeStateInfo struct {
	NodeID                     string                `json:"node_id"`
	ClusterID                  string                `json:"cluster_id"`
	Role                       string                `json:"role"` // primary, replica
	CurrentState               NodeState             `json:"current_state"`
	PreviousState              NodeState             `json:"previous_state"`
	ConsecutiveFailures        int                   `json:"consecutive_failures"`
	ConsecutiveSuccesses       int                   `json:"consecutive_successes"`
	LatencyMs                  float64               `json:"latency_ms"`
	LastFailureReason          string                `json:"last_failure_reason,omitempty"`
	LastFailureClassification  FailureClassification `json:"last_failure_classification,omitempty"`
	InMaintenance              bool                  `json:"in_maintenance"`
	MaintenanceReason          string                `json:"maintenance_reason,omitempty"`
	LastStateChange            time.Time             `json:"last_state_change"`
	LastHealthCheck            time.Time             `json:"last_health_check"`
	Thresholds                 Config                `json:"thresholds"`
}

// ClusterFailuresSummary aggregates all failure signals and node health across the cluster.
type ClusterFailuresSummary struct {
	ClusterID           string           `json:"cluster_id"`
	OverallStatus       string           `json:"overall_status"` // healthy, degraded, critical
	TotalNodes          int              `json:"total_nodes"`
	HealthyCount        int              `json:"healthy_count"`
	SuspectedCount      int              `json:"suspected_count"`
	UnavailableCount    int              `json:"unavailable_count"`
	RecoveringCount     int              `json:"recovering_count"`
	MaintenanceCount    int              `json:"maintenance_count"`
	ActiveFailures      []*FailureEvent  `json:"active_failures"`
	RecentEvents        []*FailureEvent  `json:"recent_events"`
	PartitionSuspected  bool             `json:"partition_suspected"`
	CheckedAt           time.Time        `json:"checked_at"`
}

// DataLossRisk categorizes potential data loss if a replica were to be promoted.
type DataLossRisk string

const (
	RiskZeroDataLoss       DataLossRisk = "zero_data_loss"
	RiskMinimalDataLoss    DataLossRisk = "minimal_data_loss"
	RiskPotentialDataLoss  DataLossRisk = "potential_data_loss"
	RiskIneligible         DataLossRisk = "ineligible"
)

// CandidateEligibility contains the failover assessment details for a replica candidate.
type CandidateEligibility struct {
	NodeID               string        `json:"node_id"`
	Role                 string        `json:"role"`
	State                NodeState     `json:"state"`
	SyncState            string        `json:"sync_state"` // sync, potential, async
	Streaming            bool          `json:"streaming"`
	ReplayLSN            string        `json:"replay_lsn"`
	LagBytes             int64         `json:"lag_bytes"`
	LagDurationMs        int64         `json:"lag_duration_ms"`
	RecentInterruptions  int           `json:"recent_interruptions"`
	DataLossExposure     DataLossRisk  `json:"data_loss_exposure"`
	EligibilityScore     float64       `json:"eligibility_score"` // 0.0 to 100.0
	IsEligible           bool          `json:"is_eligible"`
	AssessmentReason     string        `json:"assessment_reason"`
}

// FailoverEligibilityReport summarizes Part D: signals and rankings without promoting.
type FailoverEligibilityReport struct {
	ClusterID            string                  `json:"cluster_id"`
	PrimaryNodeID        string                  `json:"primary_node_id"`
	PrimaryState         NodeState               `json:"primary_state"`
	PrimaryCurrentLSN    string                  `json:"primary_current_lsn"`
	Candidates           []*CandidateEligibility `json:"candidates"`
	TopCandidateNodeID   string                  `json:"top_candidate_node_id,omitempty"`
	RecommendedAction    string                  `json:"recommended_action"`
	PromotionPermitted   bool                    `json:"promotion_permitted"` // Always false in this stage
	EvaluatedAt          time.Time               `json:"evaluated_at"`
}

// EventFilter specifies parameters for querying historical failure events.
type EventFilter struct {
	ClusterID string
	NodeID    string
	EventType EventType
	Limit     int
	Offset    int
}
