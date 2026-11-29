package recovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/recoverx/recoverx/internal/pitr"
)

func TestRecoveryLockIdempotency(t *testing.T) {
	eng := &engine{}
	id1 := uuid.New()
	id2 := uuid.New()

	if err := eng.acquireLock(id1); err != nil {
		t.Fatalf("expected first lock to succeed: %v", err)
	}
	if err := eng.acquireLock(id2); !errors.Is(err, ErrRecoveryInProgress) {
		t.Fatalf("expected ErrRecoveryInProgress, got %v", err)
	}
	eng.releaseLock()
	if err := eng.acquireLock(id2); err != nil {
		t.Fatalf("expected lock after release to succeed: %v", err)
	}
}

func TestIsTerminalStates(t *testing.T) {
	terminals := []State{StateCompleted, StateFailed, StateManualInterventionRequired}
	for _, s := range terminals {
		if !isTerminal(s) {
			t.Errorf("expected %s to be terminal", s)
		}
	}
	nonTerminals := []State{
		StateRecoveryRequested, StateValidating, StateBackupCheck,
		StateRestoreInProgress, StateWALReplayInProgress, StateDatabaseStarting,
		StateReplicationConfiguring, StateConsistencyCheck,
	}
	for _, s := range nonTerminals {
		if isTerminal(s) {
			t.Errorf("expected %s to be non-terminal", s)
		}
	}
}

func TestTriggerValidationSafety(t *testing.T) {
	eng := NewEngine(nil, nil, "recoverx-default", nil, nil, nil, nil, nil, nil, nil)

	// Missing confirm:true rejected
	if _, err := eng.TriggerRecovery(context.Background(), "recoverx-default", RecoveryRequest{
		RecoveryType: TypeOldPrimaryRejoin,
		TargetNodeID: "primary-1",
		Confirm:      false,
	}, "operator"); !errors.Is(err, ErrConfirmRequired) {
		t.Errorf("expected ErrConfirmRequired, got %v", err)
	}

	// PITR production overwrite without explicit approval rejected
	if _, err := eng.TriggerPITR(context.Background(), "recoverx-default", pitr.PITRRequest{
		OverwriteProduction:      true,
		ApproveProductionReplace: false,
	}, "operator"); !errors.Is(err, pitr.ErrProductionOverwriteForbidden) {
		t.Errorf("expected ErrProductionOverwriteForbidden, got %v", err)
	}
}
