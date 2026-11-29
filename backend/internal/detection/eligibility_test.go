package detection

import (
	"context"
	"testing"
)

func TestEvaluator_ZeroDataLossCandidate(t *testing.T) {
	eval := NewEvaluator()
	ctx := context.Background()

	candidates := []ReplicaCandidateInput{
		{
			NodeID:              "replica1",
			State:               StateHealthy,
			SyncState:           "sync",
			Streaming:           true,
			PrimaryLSN:          "0/21000000",
			ReplayLSN:           "0/21000000",
			LagBytes:            0,
			LagDurationMs:       0,
			RecentInterruptions: 0,
		},
		{
			NodeID:              "replica2",
			State:               StateHealthy,
			SyncState:           "potential",
			Streaming:           true,
			PrimaryLSN:          "0/21000000",
			ReplayLSN:           "0/21000000",
			LagBytes:            0,
			LagDurationMs:       0,
			RecentInterruptions: 0,
		},
	}

	report := eval.EvaluateFailoverEligibility(ctx, "recoverx-default", "primary-1", StateUnavailable, "0/21000000", candidates)

	if report.PromotionPermitted {
		t.Fatalf("VIOLATION: PromotionPermitted must be false in Prompt 4 evaluation module!")
	}
	if report.TopCandidateNodeID != "replica1" {
		t.Errorf("expected top candidate 'replica1' (sync standby), got %q", report.TopCandidateNodeID)
	}
	if len(report.Candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(report.Candidates))
	}

	c1 := report.Candidates[0]
	if c1.DataLossExposure != RiskZeroDataLoss {
		t.Errorf("expected RiskZeroDataLoss for sync replica with 0 lag, got %s", c1.DataLossExposure)
	}
	if !c1.IsEligible {
		t.Errorf("expected replica1 to be eligible")
	}
	if c1.EligibilityScore < 90.0 {
		t.Errorf("expected high eligibility score for replica1, got %.1f", c1.EligibilityScore)
	}
}

func TestEvaluator_DisqualifiesUnavailableReplica(t *testing.T) {
	eval := NewEvaluator()
	ctx := context.Background()

	candidates := []ReplicaCandidateInput{
		{
			NodeID:    "replica2",
			State:     StateUnavailable,
			SyncState: "potential",
			Streaming: false,
		},
	}

	report := eval.EvaluateFailoverEligibility(ctx, "recoverx-default", "primary-1", StateUnavailable, "0/21000000", candidates)

	if len(report.Candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(report.Candidates))
	}
	c := report.Candidates[0]
	if c.IsEligible {
		t.Errorf("expected UNAVAILABLE replica to be ineligible")
	}
	if c.DataLossExposure != RiskIneligible {
		t.Errorf("expected RiskIneligible, got %s", c.DataLossExposure)
	}
	if c.EligibilityScore != 0.0 {
		t.Errorf("expected 0.0 score, got %.1f", c.EligibilityScore)
	}
}
