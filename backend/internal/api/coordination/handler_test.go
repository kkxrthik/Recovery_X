package coordination

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/recoverx/recoverx/internal/coordination"
)

type mockCoordinator struct {
	coordination.Coordinator
	leader *coordination.LeaderInfo
	status *coordination.ClusterCoordinationStatus
	events []*coordination.CoordinationEvent
}

func (m *mockCoordinator) GetLeader(ctx context.Context) (*coordination.LeaderInfo, error) {
	if m.leader == nil {
		return nil, coordination.ErrNoLeader
	}
	return m.leader, nil
}

func (m *mockCoordinator) GetStatus(ctx context.Context) (*coordination.ClusterCoordinationStatus, error) {
	return m.status, nil
}

func (m *mockCoordinator) GetEvents(ctx context.Context, limit int) ([]*coordination.CoordinationEvent, error) {
	return m.events, nil
}

func TestCoordinationHandler_Routes(t *testing.T) {
	mock := &mockCoordinator{
		leader: &coordination.LeaderInfo{
			LeaderID: "controller-1",
			LeaseID:  9999,
			Term:     1,
			IsLeader: true,
		},
		status: &coordination.ClusterCoordinationStatus{
			ClusterID:     "recoverx-default",
			QuorumHealthy: true,
			TotalMembers:  3,
			HealthyMembers: 3,
		},
		events: []*coordination.CoordinationEvent{
			{
				ID:        uuid.New(),
				ClusterID: "recoverx-default",
				EventType: "leader_elected",
				LeaderID:  "controller-1",
				OccurredAt: time.Now().UTC(),
			},
		},
	}

	h := NewHandler(mock)
	r := chi.NewRouter()
	r.Get("/api/coordination/leader", h.GetLeader)
	r.Get("/api/coordination/status", h.GetStatus)
	r.Get("/api/coordination/events", h.GetEvents)

	// 1. GET /api/coordination/leader
	req := httptest.NewRequest(http.MethodGet, "/api/coordination/leader", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/coordination/leader expected 200, got %d", rec.Code)
	}

	// 2. GET /api/coordination/status
	req = httptest.NewRequest(http.MethodGet, "/api/coordination/status", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/coordination/status expected 200, got %d", rec.Code)
	}

	// 3. GET /api/coordination/events
	req = httptest.NewRequest(http.MethodGet, "/api/coordination/events", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/coordination/events expected 200, got %d", rec.Code)
	}
}
