package cluster_test

import (
	"context"
	"testing"

	"github.com/recoverx/recoverx/internal/cluster"
)

func TestClusterManager_StaticTopology(t *testing.T) {
	mgr := cluster.New(nil, "postgres-primary", 5432)

	topo, err := mgr.GetTopology(context.Background())
	if err != nil {
		t.Fatalf("unexpected error getting topology: %v", err)
	}

	if topo.Total != 3 {
		t.Errorf("expected 3 nodes in topology, got %d", topo.Total)
	}

	if topo.Primary == nil || topo.Primary.Role != cluster.RolePrimary {
		t.Errorf("expected valid primary node")
	}

	if len(topo.Replicas) != 2 {
		t.Errorf("expected 2 replicas, got %d", len(topo.Replicas))
	}

	primary, err := mgr.GetPrimary(context.Background())
	if err != nil {
		t.Fatalf("unexpected error getting primary: %v", err)
	}
	if primary.Host != "postgres-primary" {
		t.Errorf("expected primary host 'postgres-primary', got %s", primary.Host)
	}

	nodes, err := mgr.GetNodes(context.Background())
	if err != nil {
		t.Fatalf("unexpected error getting nodes: %v", err)
	}
	if len(nodes) != 3 {
		t.Errorf("expected 3 total nodes, got %d", len(nodes))
	}
}
