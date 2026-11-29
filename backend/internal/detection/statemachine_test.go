package detection

import (
	"testing"
)

func TestStateMachine_SingleFailureNeverTriggersUnavailable(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SuspectThreshold = 1
	cfg.UnavailableThreshold = 3
	sm := NewStateMachine("node-1", "recoverx-default", "primary", cfg)

	// Baseline
	if sm.Info().CurrentState != StateHealthy {
		t.Fatalf("expected initial state HEALTHY, got %s", sm.Info().CurrentState)
	}

	// Probe 1: Single failure
	outcome := sm.ProcessCheck(false, ClassTransientNetwork, "connection reset by peer", 2.5)

	if !outcome.StateChanged {
		t.Errorf("expected state change from HEALTHY to SUSPECTED")
	}
	if outcome.ToState != StateSuspected {
		t.Errorf("expected transition to SUSPECTED on 1 failure, got %s", outcome.ToState)
	}
	if outcome.ToState == StateUnavailable {
		t.Fatalf("VIOLATION: single failed health check triggered UNAVAILABLE state!")
	}
	if outcome.Event == nil {
		t.Errorf("expected failure event to be generated")
	}
	if outcome.CurrentInfo.ConsecutiveFailures != 1 {
		t.Errorf("expected 1 consecutive failure, got %d", outcome.CurrentInfo.ConsecutiveFailures)
	}
}

func TestStateMachine_ConsecutiveFailuresThreshold(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SuspectThreshold = 1
	cfg.UnavailableThreshold = 3
	sm := NewStateMachine("node-1", "recoverx-default", "replica", cfg)

	// Failure 1: HEALTHY -> SUSPECTED
	out1 := sm.ProcessCheck(false, ClassConnectionTimeout, "deadline exceeded", 2000.0)
	if out1.ToState != StateSuspected {
		t.Errorf("expected SUSPECTED on failure 1, got %s", out1.ToState)
	}

	// Failure 2: Still SUSPECTED (threshold is 3)
	out2 := sm.ProcessCheck(false, ClassConnectionTimeout, "deadline exceeded", 2000.0)
	if out2.StateChanged {
		t.Errorf("expected no state change on failure 2 (still SUSPECTED), got %s", out2.ToState)
	}
	if out2.ToState != StateSuspected {
		t.Errorf("expected still SUSPECTED on failure 2, got %s", out2.ToState)
	}
	if out2.CurrentInfo.ConsecutiveFailures != 2 {
		t.Errorf("expected 2 consecutive failures, got %d", out2.CurrentInfo.ConsecutiveFailures)
	}

	// Failure 3: Reaches UnavailableThreshold -> SUSPECTED -> UNAVAILABLE
	out3 := sm.ProcessCheck(false, ClassProcessCrash, "connection refused", 0.5)
	if !out3.StateChanged {
		t.Errorf("expected state change on failure 3")
	}
	if out3.ToState != StateUnavailable {
		t.Errorf("expected UNAVAILABLE on failure 3, got %s", out3.ToState)
	}
	if out3.CurrentInfo.ConsecutiveFailures != 3 {
		t.Errorf("expected 3 consecutive failures, got %d", out3.CurrentInfo.ConsecutiveFailures)
	}
}

func TestStateMachine_TransientRecoveryFromSuspected(t *testing.T) {
	cfg := DefaultConfig()
	sm := NewStateMachine("node-1", "recoverx-default", "replica", cfg)

	// Failure 1: moves to SUSPECTED
	sm.ProcessCheck(false, ClassTransientNetwork, "socket error", 1.0)
	if sm.Info().CurrentState != StateSuspected {
		t.Fatalf("expected SUSPECTED, got %s", sm.Info().CurrentState)
	}

	// Success on probe 2: returns to HEALTHY
	out := sm.ProcessCheck(true, ClassNone, "", 1.2)
	if !out.StateChanged {
		t.Errorf("expected state change back to HEALTHY")
	}
	if out.ToState != StateHealthy {
		t.Errorf("expected HEALTHY, got %s", out.ToState)
	}
	if out.CurrentInfo.ConsecutiveFailures != 0 {
		t.Errorf("expected consecutive failures reset to 0, got %d", out.CurrentInfo.ConsecutiveFailures)
	}
}

func TestStateMachine_RecoveryProbationLifecycle(t *testing.T) {
	cfg := DefaultConfig()
	cfg.UnavailableThreshold = 2
	cfg.RecoverySuccessThreshold = 2
	sm := NewStateMachine("node-1", "recoverx-default", "replica", cfg)

	// Drive to UNAVAILABLE
	sm.ProcessCheck(false, ClassProcessCrash, "err", 0.1)
	sm.ProcessCheck(false, ClassProcessCrash, "err", 0.1)
	if sm.Info().CurrentState != StateUnavailable {
		t.Fatalf("expected UNAVAILABLE, got %s", sm.Info().CurrentState)
	}

	// Probe 1 success: UNAVAILABLE -> RECOVERING
	out1 := sm.ProcessCheck(true, ClassNone, "", 1.0)
	if out1.ToState != StateRecovering {
		t.Errorf("expected RECOVERING on first successful check, got %s", out1.ToState)
	}
	if out1.CurrentInfo.ConsecutiveSuccesses != 1 {
		t.Errorf("expected 1 consecutive success, got %d", out1.CurrentInfo.ConsecutiveSuccesses)
	}

	// Probe 2 success: completes probation -> HEALTHY
	out2 := sm.ProcessCheck(true, ClassNone, "", 1.0)
	if out2.ToState != StateHealthy {
		t.Errorf("expected HEALTHY on completing recovery probation, got %s", out2.ToState)
	}
}

func TestStateMachine_MaintenanceMode(t *testing.T) {
	cfg := DefaultConfig()
	sm := NewStateMachine("node-1", "recoverx-default", "replica", cfg)

	// Enter maintenance
	outEnter := sm.SetMaintenance(true, "scheduled kernel upgrade")
	if outEnter.ToState != StateMaintenance {
		t.Errorf("expected state MAINTENANCE, got %s", outEnter.ToState)
	}
	if !outEnter.CurrentInfo.InMaintenance {
		t.Errorf("expected InMaintenance=true")
	}

	// Failed probes during maintenance should NOT change state
	outProbe := sm.ProcessCheck(false, ClassProcessCrash, "connection refused", 0.1)
	if outProbe.StateChanged {
		t.Errorf("expected state not to change during maintenance")
	}
	if outProbe.ToState != StateMaintenance {
		t.Errorf("expected to remain in MAINTENANCE, got %s", outProbe.ToState)
	}

	// Exit maintenance
	outExit := sm.SetMaintenance(false, "")
	if outExit.ToState != StateRecovering {
		t.Errorf("expected transition to RECOVERING when exiting maintenance, got %s", outExit.ToState)
	}
	if outExit.CurrentInfo.InMaintenance {
		t.Errorf("expected InMaintenance=false")
	}
}
