package detection

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/recoverx/recoverx/internal/wal"
)

// Evaluator assesses cluster replica candidates for failover eligibility.
type Evaluator struct{}

// NewEvaluator creates a new failover eligibility evaluation module.
func NewEvaluator() *Evaluator {
	return &Evaluator{}
}

// ReplicaCandidateInput provides all telemetry signals required to evaluate a single replica.
type ReplicaCandidateInput struct {
	NodeID              string
	State               NodeState
	SyncState           string // sync, potential, async
	Streaming           bool
	PrimaryLSN          string
	ReplayLSN           string
	LagBytes            int64
	LagDurationMs       int64
	RecentInterruptions int
}

// EvaluateFailoverEligibility assesses all replica candidates and produces an eligibility report.
// STRICT SAFETY RULE: This function performs assessment ONLY. It never promotes any node.
func (e *Evaluator) EvaluateFailoverEligibility(
	ctx context.Context,
	clusterID string,
	primaryNodeID string,
	primaryState NodeState,
	primaryLSN string,
	candidates []ReplicaCandidateInput,
) *FailoverEligibilityReport {
	now := time.Now().UTC()
	report := &FailoverEligibilityReport{
		ClusterID:          clusterID,
		PrimaryNodeID:      primaryNodeID,
		PrimaryState:       primaryState,
		PrimaryCurrentLSN:  primaryLSN,
		Candidates:         make([]*CandidateEligibility, 0, len(candidates)),
		PromotionPermitted: false, // Strict safety guarantee
		EvaluatedAt:        now,
	}

	for _, cand := range candidates {
		elig := e.assessCandidate(cand, primaryLSN)
		report.Candidates = append(report.Candidates, elig)
	}

	// Sort candidates by eligibility score descending
	sort.Slice(report.Candidates, func(i, j int) bool {
		return report.Candidates[i].EligibilityScore > report.Candidates[j].EligibilityScore
	})

	if len(report.Candidates) > 0 && report.Candidates[0].IsEligible {
		top := report.Candidates[0]
		report.TopCandidateNodeID = top.NodeID
		report.RecommendedAction = fmt.Sprintf(
			"Candidate %s is top failover choice (score: %.1f, risk: %s, sync: %s, lag: %d bytes). Promotion requires manual operator trigger.",
			top.NodeID, top.EligibilityScore, top.DataLossExposure, top.SyncState, top.LagBytes,
		)
	} else {
		report.RecommendedAction = "No eligible replica candidates available for failover without severe data-loss risk."
	}

	return report
}

func (e *Evaluator) assessCandidate(c ReplicaCandidateInput, primaryLSN string) *CandidateEligibility {
	elig := &CandidateEligibility{
		NodeID:              c.NodeID,
		Role:                "replica",
		State:               c.State,
		SyncState:           c.SyncState,
		Streaming:           c.Streaming,
		ReplayLSN:           c.ReplayLSN,
		LagBytes:            c.LagBytes,
		LagDurationMs:       c.LagDurationMs,
		RecentInterruptions: c.RecentInterruptions,
	}

	// Disqualify candidates that are unavailable, not streaming, or in maintenance
	if c.State == StateUnavailable || c.State == StateMaintenance || !c.Streaming {
		elig.IsEligible = false
		elig.EligibilityScore = 0.0
		elig.DataLossExposure = RiskIneligible
		elig.AssessmentReason = fmt.Sprintf("Node is %s and not actively streaming (streaming: %t)", c.State, c.Streaming)
		return elig
	}

	// Calculate WAL distance if LSNs are present
	var hexLagBytes int64 = c.LagBytes
	if primaryLSN != "" && c.ReplayLSN != "" {
		pLSN, err1 := wal.ParseLSN(primaryLSN)
		rLSN, err2 := wal.ParseLSN(c.ReplayLSN)
		if err1 == nil && err2 == nil && pLSN >= rLSN {
			hexLagBytes = int64(pLSN - rLSN)
		}
	}
	elig.LagBytes = hexLagBytes

	// Determine data loss exposure category
	if c.SyncState == "sync" && hexLagBytes == 0 {
		elig.DataLossExposure = RiskZeroDataLoss
	} else if hexLagBytes <= 1024*1024 && c.LagDurationMs <= 1000 {
		elig.DataLossExposure = RiskMinimalDataLoss
	} else if hexLagBytes <= 16*1024*1024 {
		elig.DataLossExposure = RiskPotentialDataLoss
	} else {
		elig.DataLossExposure = RiskIneligible
		elig.IsEligible = false
		elig.EligibilityScore = 5.0
		elig.AssessmentReason = fmt.Sprintf("Replica lag too high (%d bytes > 16MB threshold)", hexLagBytes)
		return elig
	}

	// Compute composite eligibility score (0.0 - 100.0)
	score := 50.0

	// 1. Health State Score (max 20)
	if c.State == StateHealthy {
		score += 20.0
	} else if c.State == StateRecovering {
		score += 10.0
	}

	// 2. Sync Priority Score (max 25)
	if c.SyncState == "sync" {
		score += 25.0
	} else if c.SyncState == "potential" {
		score += 15.0
	} else {
		score += 5.0
	}

	// 3. Lag Penalty (deduct up to 25 points based on lag)
	if hexLagBytes == 0 {
		score += 10.0
	} else {
		// Logarithmic penalty for non-zero lag
		lagPenalty := math.Min(25.0, math.Log10(float64(hexLagBytes+1))*3.0)
		score -= lagPenalty
	}

	// 4. Interruption Penalty (deduct 5 points per recent interruption, max 15)
	interruptionPenalty := math.Min(15.0, float64(c.RecentInterruptions)*5.0)
	score -= interruptionPenalty

	if score < 0 {
		score = 0
	} else if score > 100 {
		score = 100
	}

	elig.EligibilityScore = math.Round(score*10) / 10
	elig.IsEligible = score >= 50.0

	reason := fmt.Sprintf(
		"State: %s, Sync: %s, Streaming: %t, Lag: %d bytes, Risk: %s",
		c.State, c.SyncState, c.Streaming, hexLagBytes, elig.DataLossExposure,
	)
	if c.RecentInterruptions > 0 {
		reason += fmt.Sprintf(" (%d recent interruptions)", c.RecentInterruptions)
	}
	elig.AssessmentReason = reason

	return elig
}
