package detection

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// StateMachine manages the lifecycle transitions and failure tracking for a single node.
type StateMachine struct {
	mu                         sync.RWMutex
	nodeID                     string
	clusterID                  string
	role                       string
	cfg                        Config
	currentState               NodeState
	previousState              NodeState
	consecutiveFailures        int
	consecutiveSuccesses       int
	latencyMs                  float64
	lastFailureReason          string
	lastFailureClassification  FailureClassification
	inMaintenance              bool
	maintenanceReason          string
	lastStateChange            time.Time
	lastHealthCheck            time.Time
}

// NewStateMachine instantiates an initial state machine for a node in HEALTHY state.
func NewStateMachine(nodeID, clusterID, role string, cfg Config) *StateMachine {
	now := time.Now().UTC()
	return &StateMachine{
		nodeID:               nodeID,
		clusterID:            clusterID,
		role:                 role,
		cfg:                  cfg,
		currentState:         StateHealthy,
		previousState:        StateHealthy,
		consecutiveFailures:  0,
		consecutiveSuccesses: 1,
		lastStateChange:      now,
		lastHealthCheck:      now,
	}
}

// CheckOutcome encapsulates the result of processing a single health check probe.
type CheckOutcome struct {
	StateChanged   bool
	FromState      NodeState
	ToState        NodeState
	Event          *FailureEvent
	CurrentInfo    NodeStateInfo
}

// ProcessCheck updates the node state machine based on a health check result.
func (sm *StateMachine) ProcessCheck(
	isHealthy bool,
	classification FailureClassification,
	reason string,
	latencyMs float64,
) CheckOutcome {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	now := time.Now().UTC()
	sm.lastHealthCheck = now
	sm.latencyMs = latencyMs

	outcome := CheckOutcome{
		FromState: sm.currentState,
		ToState:   sm.currentState,
	}

	// 1. If currently in administrative maintenance, suppress automatic state transitions
	if sm.inMaintenance {
		outcome.CurrentInfo = sm.exportInfoLocked()
		return outcome
	}

	if isHealthy {
		sm.consecutiveFailures = 0
		sm.consecutiveSuccesses++
		sm.lastFailureClassification = ClassNone

		switch sm.currentState {
		case StateSuspected:
			// Transient issue resolved before reaching UNAVAILABLE threshold
			sm.transitionLocked(StateHealthy, now, "node recovered before reaching unavailable threshold")
			outcome.StateChanged = true
			outcome.Event = sm.createEventLocked(
				EventRecoveryDetected,
				SeverityInfo,
				ClassTransientNetwork,
				"Node recovered from SUSPECTED to HEALTHY after successful health check",
				map[string]any{"latency_ms": latencyMs},
			)

		case StateUnavailable:
			// First successful contact with an unavailable node initiates RECOVERING
			sm.transitionLocked(StateRecovering, now, "initial contact re-established; entering probationary recovery")
			outcome.StateChanged = true
			outcome.Event = sm.createEventLocked(
				EventRecoveryDetected,
				SeverityWarning,
				ClassNone,
				"Node responded after being UNAVAILABLE; transitioning to RECOVERING",
				map[string]any{"latency_ms": latencyMs},
			)

		case StateRecovering:
			// Check if node has completed probationary recovery threshold
			if sm.consecutiveSuccesses >= sm.cfg.RecoverySuccessThreshold {
				sm.transitionLocked(StateHealthy, now, fmt.Sprintf("recovery completed with %d consecutive healthy checks", sm.consecutiveSuccesses))
				outcome.StateChanged = true
				outcome.Event = sm.createEventLocked(
					EventRecoveryDetected,
					SeverityInfo,
					ClassNone,
					fmt.Sprintf("Node successfully completed recovery with %d healthy probes", sm.consecutiveSuccesses),
					map[string]any{"consecutive_successes": sm.consecutiveSuccesses},
				)
			}

		case StateHealthy:
			// Remains healthy; no state change
		}

	} else {
		// Unhealthy probe outcome
		sm.consecutiveSuccesses = 0
		sm.consecutiveFailures++
		sm.lastFailureReason = reason
		sm.lastFailureClassification = classification

		switch sm.currentState {
		case StateHealthy:
			// Strict Rule: Never jump directly to UNAVAILABLE on a single failure!
			if sm.consecutiveFailures >= sm.cfg.SuspectThreshold {
				sm.transitionLocked(StateSuspected, now, fmt.Sprintf("health check failed (%d/%d): %s", sm.consecutiveFailures, sm.cfg.UnavailableThreshold, reason))
				outcome.StateChanged = true
				outcome.Event = sm.createEventLocked(
					EventFailureDetected,
					SeverityWarning,
					classification,
					fmt.Sprintf("Node health check failed (%d consecutive). State changed to SUSPECTED (threshold: %d for UNAVAILABLE)", sm.consecutiveFailures, sm.cfg.UnavailableThreshold),
					map[string]any{"reason": reason, "classification": classification, "failures": sm.consecutiveFailures},
				)
			}

		case StateSuspected:
			// Check if consecutive failure threshold is breached for UNAVAILABLE
			if sm.consecutiveFailures >= sm.cfg.UnavailableThreshold {
				sm.transitionLocked(StateUnavailable, now, fmt.Sprintf("consecutive failures reached threshold (%d): %s", sm.consecutiveFailures, reason))
				outcome.StateChanged = true
				outcome.Event = sm.createEventLocked(
					EventStateChanged,
					SeverityCritical,
					classification,
					fmt.Sprintf("Node reached %d consecutive failures. State changed from SUSPECTED to UNAVAILABLE", sm.consecutiveFailures),
					map[string]any{"reason": reason, "classification": classification, "failures": sm.consecutiveFailures},
				)
			}

		case StateRecovering:
			// Failed while in recovery probation
			sm.transitionLocked(StateSuspected, now, fmt.Sprintf("probe failed during recovery probation: %s", reason))
			outcome.StateChanged = true
			outcome.Event = sm.createEventLocked(
				EventFailureDetected,
				SeverityWarning,
				classification,
				fmt.Sprintf("Node failed probe during recovery probation (%s); returned to SUSPECTED", reason),
				map[string]any{"reason": reason},
			)

		case StateUnavailable:
			// Already UNAVAILABLE; consecutive failures counter increments
		}
	}

	outcome.ToState = sm.currentState
	outcome.CurrentInfo = sm.exportInfoLocked()
	return outcome
}

// SetMaintenance enables or disables administrative maintenance mode.
func (sm *StateMachine) SetMaintenance(enabled bool, reason string) CheckOutcome {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	now := time.Now().UTC()
	outcome := CheckOutcome{
		FromState: sm.currentState,
	}

	if enabled {
		if sm.currentState == StateMaintenance {
			outcome.ToState = StateMaintenance
			outcome.CurrentInfo = sm.exportInfoLocked()
			return outcome
		}

		sm.inMaintenance = true
		sm.maintenanceReason = reason
		sm.transitionLocked(StateMaintenance, now, fmt.Sprintf("administrative maintenance enabled: %s", reason))
		outcome.StateChanged = true
		outcome.ToState = StateMaintenance
		outcome.Event = sm.createEventLocked(
			EventMaintenanceEntered,
			SeverityInfo,
			ClassMaintenance,
			fmt.Sprintf("Node placed into MAINTENANCE mode: %s", reason),
			map[string]any{"reason": reason},
		)
	} else {
		if !sm.inMaintenance && sm.currentState != StateMaintenance {
			outcome.ToState = sm.currentState
			outcome.CurrentInfo = sm.exportInfoLocked()
			return outcome
		}

		sm.inMaintenance = false
		sm.maintenanceReason = ""
		sm.consecutiveFailures = 0
		sm.consecutiveSuccesses = 0
		// Exiting maintenance places node in probationary RECOVERING
		sm.transitionLocked(StateRecovering, now, "exited administrative maintenance; evaluating recovery")
		outcome.StateChanged = true
		outcome.ToState = StateRecovering
		outcome.Event = sm.createEventLocked(
			EventMaintenanceExited,
			SeverityInfo,
			ClassNone,
			"Node exited MAINTENANCE mode; placed into RECOVERING probation",
			nil,
		)
	}

	outcome.CurrentInfo = sm.exportInfoLocked()
	return outcome
}

func (sm *StateMachine) transitionLocked(newState NodeState, at time.Time, reason string) {
	sm.previousState = sm.currentState
	sm.currentState = newState
	sm.lastStateChange = at
}

func (sm *StateMachine) createEventLocked(
	eventType EventType,
	severity EventSeverity,
	classification FailureClassification,
	message string,
	details map[string]any,
) *FailureEvent {
	return &FailureEvent{
		ID:                  uuid.New(),
		ClusterID:           sm.clusterID,
		NodeID:              sm.nodeID,
		EventType:           eventType,
		Severity:            severity,
		Classification:      classification,
		FromState:           sm.previousState,
		ToState:             sm.currentState,
		ConsecutiveFailures: sm.consecutiveFailures,
		Message:             message,
		Details:             details,
		OccurredAt:          time.Now().UTC(),
	}
}

// Info returns the current state summary for the node.
func (sm *StateMachine) Info() NodeStateInfo {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.exportInfoLocked()
}

func (sm *StateMachine) exportInfoLocked() NodeStateInfo {
	return NodeStateInfo{
		NodeID:                    sm.nodeID,
		ClusterID:                 sm.clusterID,
		Role:                      sm.role,
		CurrentState:              sm.currentState,
		PreviousState:             sm.previousState,
		ConsecutiveFailures:       sm.consecutiveFailures,
		ConsecutiveSuccesses:      sm.consecutiveSuccesses,
		LatencyMs:                 sm.latencyMs,
		LastFailureReason:         sm.lastFailureReason,
		LastFailureClassification: sm.lastFailureClassification,
		InMaintenance:             sm.inMaintenance,
		MaintenanceReason:         sm.maintenanceReason,
		LastStateChange:           sm.lastStateChange,
		LastHealthCheck:           sm.lastHealthCheck,
		Thresholds:                sm.cfg,
	}
}

// SetRole updates the known role of the node (primary, replica).
func (sm *StateMachine) SetRole(role string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.role = role
}
