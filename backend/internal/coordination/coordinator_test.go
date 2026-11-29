package coordination

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestCoordinator_QuorumCalculation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := New(nil, logger, nil).(*coordinator)

	// Case 1: 3 of 3 members healthy -> Quorum OK
	members3 := []EtcdMember{
		{ID: "m1", IsHealthy: true},
		{ID: "m2", IsHealthy: true},
		{ID: "m3", IsHealthy: true},
	}
	c.updateQuorumStatus(true, members3)
	if !c.HasQuorum() {
		t.Errorf("expected quorum with 3/3 healthy members")
	}

	// Case 2: 1 member down (2 of 3 healthy) -> Quorum OK (majority 2/3)
	members2 := []EtcdMember{
		{ID: "m1", IsHealthy: true},
		{ID: "m2", IsHealthy: true},
		{ID: "m3", IsHealthy: false},
	}
	c.updateQuorumStatus(true, members2)
	if !c.HasQuorum() {
		t.Errorf("expected quorum with 2/3 healthy members")
	}

	// Case 3: 2 members down (1 of 3 healthy) -> Quorum LOST! Fail closed!
	members1 := []EtcdMember{
		{ID: "m1", IsHealthy: true},
		{ID: "m2", IsHealthy: false},
		{ID: "m3", IsHealthy: false},
	}
	c.updateQuorumStatus(false, members1)
	if c.HasQuorum() {
		t.Errorf("expected quorum LOST with 1/3 healthy members")
	}
	if c.IsLeader() {
		t.Errorf("VIOLATION: leader status must be revoked when etcd quorum is lost!")
	}
}

func TestCoordinator_LeadershipFailClosed(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := New(nil, logger, nil).(*coordinator)

	c.mu.Lock()
	c.isLeader = true
	c.hasQuorum = true
	c.currentLeader = &LeaderInfo{
		LeaderID:  "controller-1",
		LeaseID:   12345,
		Term:      1,
		ElectedAt: time.Now().UTC(),
		IsLeader:  true,
	}
	c.mu.Unlock()

	if !c.IsLeader() {
		t.Fatalf("expected initial leader status true")
	}

	// Simulate quorum loss
	c.updateQuorumStatus(false, nil)

	// Must immediately fail closed
	if c.IsLeader() {
		t.Fatalf("VIOLATION: controller must not remain leader when quorum is lost")
	}

	leader, err := c.GetLeader(context.Background())
	if err == nil && leader != nil && leader.IsLeader {
		t.Fatalf("expected leader to be invalid after quorum loss")
	}
}
