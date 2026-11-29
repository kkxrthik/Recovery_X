package detection

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/recoverx/recoverx/internal/detection"
)

type mockEngine struct {
	detection.Engine
	state     *detection.NodeStateInfo
	events    []*detection.FailureEvent
	summary   *detection.ClusterFailuresSummary
	report    *detection.FailoverEligibilityReport
	maintNode *detection.NodeStateInfo
}

func (m *mockEngine) GetNodeState(ctx context.Context, nodeID string) (*detection.NodeStateInfo, error) {
	if nodeID == "non-existent" {
		return nil, detection.ErrNodeNotFound
	}
	return m.state, nil
}

func (m *mockEngine) GetClusterFailures(ctx context.Context, clusterID string) (*detection.ClusterFailuresSummary, error) {
	return m.summary, nil
}

func (m *mockEngine) GetEvents(ctx context.Context, filter detection.EventFilter) ([]*detection.FailureEvent, error) {
	return m.events, nil
}

func (m *mockEngine) GetEventByID(ctx context.Context, id string) (*detection.FailureEvent, error) {
	for _, ev := range m.events {
		if ev.ID.String() == id {
			return ev, nil
		}
	}
	return nil, detection.ErrEventNotFound
}

func (m *mockEngine) SetMaintenance(ctx context.Context, nodeID string, enabled bool, reason string) (*detection.NodeStateInfo, error) {
	return m.maintNode, nil
}

func (m *mockEngine) EvaluateFailoverEligibility(ctx context.Context, clusterID string) (*detection.FailoverEligibilityReport, error) {
	return m.report, nil
}

func TestHandler_Routes(t *testing.T) {
	testUUID := uuid.New()
	mockEv := &detection.FailureEvent{
		ID:        testUUID,
		ClusterID: "recoverx-default",
		NodeID:    "replica2",
		EventType: detection.EventFailureDetected,
		FromState: detection.StateHealthy,
		ToState:   detection.StateSuspected,
		Message:   "probe failed",
	}

	mock := &mockEngine{
		state: &detection.NodeStateInfo{
			NodeID:       "replica1",
			CurrentState: detection.StateHealthy,
		},
		events: []*detection.FailureEvent{mockEv},
		summary: &detection.ClusterFailuresSummary{
			ClusterID:     "recoverx-default",
			OverallStatus: "healthy",
		},
		report: &detection.FailoverEligibilityReport{
			ClusterID:          "recoverx-default",
			PromotionPermitted: false,
		},
		maintNode: &detection.NodeStateInfo{
			NodeID:        "replica2",
			CurrentState:  detection.StateMaintenance,
			InMaintenance: true,
		},
	}

	h := NewHandler(mock)
	r := chi.NewRouter()
	r.Get("/api/events", h.GetEvents)
	r.Get("/api/events/{id}", h.GetEventByID)
	r.Get("/api/nodes/{id}/state", h.GetNodeState)
	r.Get("/api/clusters/{id}/failures", h.GetClusterFailures)
	r.Get("/api/clusters/{id}/failover-eligibility", h.GetFailoverEligibility)
	r.Post("/api/nodes/{id}/maintenance", h.SetMaintenance)

	// 1. GET /api/events
	req := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/events expected 200, got %d", rec.Code)
	}

	// 2. GET /api/events/{id}
	req = httptest.NewRequest(http.MethodGet, "/api/events/"+testUUID.String(), nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/events/{id} expected 200, got %d", rec.Code)
	}

	// 3. GET /api/nodes/replica1/state
	req = httptest.NewRequest(http.MethodGet, "/api/nodes/replica1/state", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/nodes/replica1/state expected 200, got %d", rec.Code)
	}

	// 4. GET /api/clusters/default/failures
	req = httptest.NewRequest(http.MethodGet, "/api/clusters/default/failures", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/clusters/default/failures expected 200, got %d", rec.Code)
	}

	// 5. GET /api/clusters/default/failover-eligibility
	req = httptest.NewRequest(http.MethodGet, "/api/clusters/default/failover-eligibility", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/clusters/default/failover-eligibility expected 200, got %d", rec.Code)
	}

	// 6. POST /api/nodes/replica2/maintenance
	body, _ := json.Marshal(MaintenanceRequest{Enabled: true, Reason: "upgrade"})
	req = httptest.NewRequest(http.MethodPost, "/api/nodes/replica2/maintenance", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("POST /api/nodes/replica2/maintenance expected 200, got %d", rec.Code)
	}
}
