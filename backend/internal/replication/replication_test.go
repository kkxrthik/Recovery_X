package replication_test

import (
	"context"
	"testing"

	"github.com/recoverx/recoverx/internal/replication"
)

func TestReplicationMonitor_NilPool(t *testing.T) {
	mon := replication.New(nil)

	_, err := mon.GetLag(context.Background(), "replica1")
	if err == nil {
		t.Errorf("expected error when pool is nil")
	}

	_, err = mon.GetSlots(context.Background())
	if err == nil {
		t.Errorf("expected error when pool is nil")
	}

	_, err = mon.StreamStatus(context.Background(), "replica1")
	if err == nil {
		t.Errorf("expected error when pool is nil")
	}

	_, err = mon.GetOverview(context.Background())
	if err == nil {
		t.Errorf("expected error when pool is nil")
	}

	_, err = mon.CheckDesync(context.Background(), "replica1", "replica1_slot")
	if err == nil {
		t.Errorf("expected error when pool is nil")
	}
}
