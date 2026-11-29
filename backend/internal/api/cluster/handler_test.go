package cluster_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	apicluster "github.com/recoverx/recoverx/internal/api/cluster"
	"github.com/recoverx/recoverx/internal/cluster"
)

type mockClusterManager struct {
	topology *cluster.Topology
	nodes    []*cluster.Node
	err      error
}

func (m *mockClusterManager) GetNodes(ctx context.Context) ([]*cluster.Node, error) {
	return m.nodes, m.err
}

func (m *mockClusterManager) GetPrimary(ctx context.Context) (*cluster.Node, error) {
	if m.topology != nil {
		return m.topology.Primary, m.err
	}
	return nil, m.err
}

func (m *mockClusterManager) GetTopology(ctx context.Context) (*cluster.Topology, error) {
	return m.topology, m.err
}

func TestClusterHandler_Topology(t *testing.T) {
	mockMgr := &mockClusterManager{
		topology: &cluster.Topology{
			Primary: &cluster.Node{
				ID:     "primary-1",
				Name:   "postgres-primary",
				Role:   cluster.RolePrimary,
				Host:   "postgres-primary",
				Port:   5432,
				Status: "healthy",
			},
			Replicas: []*cluster.Node{
				{ID: "replica-1", Name: "postgres-replica1", Role: cluster.RoleReplica, Host: "postgres-replica1", Port: 5432, Status: "healthy"},
				{ID: "replica-2", Name: "postgres-replica2", Role: cluster.RoleReplica, Host: "postgres-replica2", Port: 5432, Status: "healthy"},
			},
			Total: 3,
		},
	}

	h := apicluster.NewHandler(mockMgr)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/cluster/topology", nil)
	rr := httptest.NewRecorder()

	h.Topology(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var topo cluster.Topology
	if err := json.NewDecoder(rr.Body).Decode(&topo); err != nil {
		t.Fatalf("failed to decode json response: %v", err)
	}

	if topo.Total != 3 {
		t.Errorf("expected 3 nodes, got %d", topo.Total)
	}
	if topo.Primary.Name != "postgres-primary" {
		t.Errorf("expected primary 'postgres-primary', got %s", topo.Primary.Name)
	}
	if len(topo.Replicas) != 2 {
		t.Errorf("expected 2 replicas, got %d", len(topo.Replicas))
	}
}

func TestClusterHandler_Nodes(t *testing.T) {
	mockMgr := &mockClusterManager{
		nodes: []*cluster.Node{
			{ID: "node-1", Name: "postgres-primary", Role: cluster.RolePrimary, Port: 5432, Status: "healthy"},
			{ID: "node-2", Name: "postgres-replica1", Role: cluster.RoleReplica, Port: 5432, Status: "healthy"},
		},
	}

	h := apicluster.NewHandler(mockMgr)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/cluster/nodes", nil)
	rr := httptest.NewRecorder()

	h.Nodes(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp struct {
		Nodes []*cluster.Node `json:"nodes"`
		Count int             `json:"count"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Count != 2 {
		t.Errorf("expected count 2, got %d", resp.Count)
	}
}
