package failover

import (
	"testing"

	"github.com/google/uuid"
	"github.com/recoverx/recoverx/internal/detection"
)

func TestScoreReplica_SyncZeroLagIsZeroDataLoss(t *testing.T) {
	score, risk, eligible, _ := scoreReplica("sync", true, 0)
	if !eligible {
		t.Fatalf("expected sync replica with 0 lag to be eligible")
	}
	if risk != detection.RiskZeroDataLoss {
		t.Fatalf("expected RiskZeroDataLoss, got %s", risk)
	}
	if score != 100.0 {
		t.Fatalf("expected score 100.0, got %.1f", score)
	}
	if mapDataLossEstimate(risk) != DataLossZero {
		t.Fatalf("expected DataLossZero")
	}
}

func TestScoreReplica_AsyncWithLagNotZeroDataLoss(t *testing.T) {
	_, risk, eligible, _ := scoreReplica("async", true, 4096)
	if !eligible {
		t.Fatalf("expected streaming async replica to be eligible")
	}
	if risk == detection.RiskZeroDataLoss {
		t.Fatalf("must never claim zero data loss for async replica with lag")
	}
	if mapDataLossEstimate(risk) == DataLossZero {
		t.Fatalf("must never map async lag to DataLossZero")
	}
}

func TestScoreReplica_NotStreamingIneligible(t *testing.T) {
	score, risk, eligible, _ := scoreReplica("sync", false, 0)
	if eligible {
		t.Fatalf("expected non-streaming replica to be ineligible")
	}
	if risk != detection.RiskIneligible {
		t.Fatalf("expected RiskIneligible, got %s", risk)
	}
	if score != 0 {
		t.Fatalf("expected score 0, got %.1f", score)
	}
}

func TestSelectBestReplica(t *testing.T) {
	candidates := []ReplicaCandidate{
		{NodeID: "replica2", SyncState: "potential", IsStreaming: true, EligibilityScore: 80, IsEligible: true},
		{NodeID: "replica1", SyncState: "sync", IsStreaming: true, EligibilityScore: 100, IsEligible: true},
		{NodeID: "replica3", SyncState: "async", IsStreaming: false, EligibilityScore: 0, IsEligible: false},
	}

	best := selectBestReplica(candidates, "")
	if best == nil || best.NodeID != "replica1" {
		t.Fatalf("expected replica1 to be selected, got %v", best)
	}

	// Preferred replica override when eligible
	pref := selectBestReplica(candidates, "replica2")
	if pref == nil || pref.NodeID != "replica2" {
		t.Fatalf("expected replica2 when explicitly preferred, got %v", pref)
	}

	// Preferred ineligible replica -> returns nil (requires manual intervention)
	inelig := selectBestReplica(candidates, "replica3")
	if inelig != nil {
		t.Fatalf("expected nil when preferred replica is ineligible, got %v", inelig)
	}

	// No eligible replicas at all -> returns nil
	none := selectBestReplica([]ReplicaCandidate{
		{NodeID: "replica1", IsEligible: false},
	}, "")
	if none != nil {
		t.Fatalf("expected nil when no replicas are eligible")
	}
}

func TestEngineLockIdempotency(t *testing.T) {
	eng := &engine{}
	id1 := uuid.New()
	id2 := uuid.New()

	if err := eng.acquireLock(id1); err != nil {
		t.Fatalf("expected first acquireLock to succeed: %v", err)
	}
	if err := eng.acquireLock(id2); err == nil {
		t.Fatalf("expected concurrent acquireLock to fail with ErrFailoverInProgress")
	}
	eng.releaseLock()
	if err := eng.acquireLock(id2); err != nil {
		t.Fatalf("expected acquireLock after release to succeed: %v", err)
	}
}

func TestIsTerminalState(t *testing.T) {
	terminals := []State{StateCompleted, StateFailed, StateManualInterventionRequired}
	for _, s := range terminals {
		if !isTerminalState(s) {
			t.Errorf("expected %s to be terminal", s)
		}
	}
	nonTerminals := []State{StateInitiated, StateFailureConfirmed, StateFencingInProgress, StateFencingVerified, StateReplicaSelected, StatePromotionInProgress, StatePromotionVerified}
	for _, s := range nonTerminals {
		if isTerminalState(s) {
			t.Errorf("expected %s to be non-terminal", s)
		}
	}
}
