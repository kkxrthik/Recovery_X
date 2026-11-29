package monitoring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/monitoring"
	"github.com/recoverx/recoverx/internal/wal"
)

type mockEngine struct {
	clusterHealth *monitoring.ClusterHealth
	overview      *monitoring.ClusterOverview
	nodes         []*monitoring.NodeMetrics
	nodeHealth    *monitoring.NodeHealthSummary
	nodeRepl      *monitoring.NodeReplicationMetrics
	nodeWAL       *monitoring.NodeWALMetrics
	backups       *monitoring.BackupOverview
	backupItem    *backup.BackupMetadata
}

func (m *mockEngine) Start(ctx context.Context) error { return nil }
func (m *mockEngine) Stop()                           {}
func (m *mockEngine) CollectNow(ctx context.Context) ([]*monitoring.NodeMetrics, error) {
	return m.nodes, nil
}
func (m *mockEngine) GetClusterHealth(ctx context.Context, clusterID string) (*monitoring.ClusterHealth, error) {
	return m.clusterHealth, nil
}
func (m *mockEngine) GetClusterOverview(ctx context.Context) (*monitoring.ClusterOverview, error) {
	return m.overview, nil
}
func (m *mockEngine) GetNodesMetrics(ctx context.Context) ([]*monitoring.NodeMetrics, error) {
	return m.nodes, nil
}
func (m *mockEngine) GetNodeHealth(ctx context.Context, nodeID string) (*monitoring.NodeHealthSummary, error) {
	if nodeID == "nonexistent" {
		return nil, monitoring.ErrNodeNotFound
	}
	return m.nodeHealth, nil
}
func (m *mockEngine) GetNodeReplication(ctx context.Context, nodeID string) (*monitoring.NodeReplicationMetrics, error) {
	if nodeID == "nonexistent" {
		return nil, monitoring.ErrNodeNotFound
	}
	return m.nodeRepl, nil
}
func (m *mockEngine) GetNodeWAL(ctx context.Context, nodeID string) (*monitoring.NodeWALMetrics, error) {
	if nodeID == "nonexistent" {
		return nil, monitoring.ErrNodeNotFound
	}
	return m.nodeWAL, nil
}
func (m *mockEngine) GetBackups(ctx context.Context) (*monitoring.BackupOverview, error) {
	return m.backups, nil
}
func (m *mockEngine) GetBackupByID(ctx context.Context, id string) (*backup.BackupMetadata, error) {
	if id == "nonexistent" {
		return nil, monitoring.ErrBackupNotFound
	}
	return m.backupItem, nil
}

func setupTestRouter(engine monitoring.Engine) *chi.Mux {
	r := chi.NewRouter()
	h := NewHandler(engine)

	r.Get("/api/clusters", h.GetClusters)
	r.Get("/api/clusters/{id}/health", h.GetClusterHealth)
	r.Get("/api/nodes", h.GetNodes)
	r.Get("/api/nodes/{id}/health", h.GetNodeHealth)
	r.Get("/api/nodes/{id}/replication", h.GetNodeReplication)
	r.Get("/api/nodes/{id}/wal", h.GetNodeWAL)
	r.Get("/api/backups", h.GetBackups)
	r.Get("/api/backups/{id}", h.GetBackupByID)

	return r
}

func TestGetClusters(t *testing.T) {
	mock := &mockEngine{
		overview: &monitoring.ClusterOverview{
			ID:     "recoverx-test",
			Name:   "Test Cluster",
			Status: "healthy",
		},
	}
	r := setupTestRouter(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/clusters", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res["count"] != float64(1) {
		t.Errorf("expected count 1, got %v", res["count"])
	}
}

func TestGetClusterHealth(t *testing.T) {
	mock := &mockEngine{
		clusterHealth: &monitoring.ClusterHealth{
			ClusterID:    "recoverx-test",
			Status:       "healthy",
			TotalNodes:   3,
			HealthyNodes: 3,
		},
	}
	r := setupTestRouter(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/clusters/default/health", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res monitoring.ClusterHealth
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res.Status != "healthy" {
		t.Errorf("expected status 'healthy', got %q", res.Status)
	}
}

func TestGetNodes(t *testing.T) {
	mock := &mockEngine{
		nodes: []*monitoring.NodeMetrics{
			{NodeID: "primary", Role: "primary", IsAvailable: true},
			{NodeID: "replica1", Role: "replica", IsAvailable: true},
		},
	}
	r := setupTestRouter(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/nodes", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res["count"] != float64(2) {
		t.Errorf("expected count 2, got %v", res["count"])
	}
}

func TestGetNodeHealth(t *testing.T) {
	mock := &mockEngine{
		nodeHealth: &monitoring.NodeHealthSummary{
			NodeID:    "postgres-primary",
			Role:      "primary",
			IsHealthy: true,
			Status:    "connected",
		},
	}
	r := setupTestRouter(mock)

	// 1. Success
	req := httptest.NewRequest(http.MethodGet, "/api/nodes/postgres-primary/health", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	// 2. Not found
	reqNF := httptest.NewRequest(http.MethodGet, "/api/nodes/nonexistent/health", nil)
	recNF := httptest.NewRecorder()
	r.ServeHTTP(recNF, reqNF)

	if recNF.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", recNF.Code)
	}
}

func TestGetNodeReplication(t *testing.T) {
	mock := &mockEngine{
		nodeRepl: &monitoring.NodeReplicationMetrics{
			NodeID:         "replica1",
			Role:           "replica",
			SyncState:      "sync",
			Streaming:      true,
			ReplayLagBytes: 0,
		},
	}
	r := setupTestRouter(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/nodes/replica1/replication", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res monitoring.NodeReplicationMetrics
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res.SyncState != "sync" {
		t.Errorf("expected sync_state 'sync', got %q", res.SyncState)
	}
}

func TestGetNodeWAL(t *testing.T) {
	mock := &mockEngine{
		nodeWAL: &monitoring.NodeWALMetrics{
			NodeID:         "postgres-primary",
			Role:           "primary",
			TimelineID:     1,
			CurrentLSN:     "0/19000000",
			CurrentWALFile: "000000010000000000000019",
			Semantics:      wal.DefaultWALSemantics(),
		},
	}
	r := setupTestRouter(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/nodes/postgres-primary/wal", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res monitoring.NodeWALMetrics
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res.CurrentLSN != "0/19000000" {
		t.Errorf("expected LSN '0/19000000', got %q", res.CurrentLSN)
	}
}

func TestGetBackupsAndByID(t *testing.T) {
	item := &backup.BackupMetadata{
		ID:        "20261121-full",
		Type:      backup.BackupFull,
		Status:    "completed",
		CreatedAt: time.Now(),
	}
	mock := &mockEngine{
		backups: &monitoring.BackupOverview{
			Backups:      []*backup.BackupMetadata{item},
			Count:        1,
			LatestBackup: item,
		},
		backupItem: item,
	}
	r := setupTestRouter(mock)

	// 1. List
	reqList := httptest.NewRequest(http.MethodGet, "/api/backups", nil)
	recList := httptest.NewRecorder()
	r.ServeHTTP(recList, reqList)

	if recList.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recList.Code)
	}

	// 2. By ID
	reqID := httptest.NewRequest(http.MethodGet, "/api/backups/20261121-full", nil)
	recID := httptest.NewRecorder()
	r.ServeHTTP(recID, reqID)

	if recID.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recID.Code)
	}

	// 3. Not found
	reqNF := httptest.NewRequest(http.MethodGet, "/api/backups/nonexistent", nil)
	recNF := httptest.NewRecorder()
	r.ServeHTTP(recNF, reqNF)

	if recNF.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", recNF.Code)
	}
}
