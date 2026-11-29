package fencing

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/fencing"
)

type mockFencer struct {
	fencing.FencingManager
	statuses map[string]*fencing.FenceStatus
}

func (m *mockFencer) Fence(ctx context.Context, nodeID string, method fencing.FenceMethod) (*fencing.FenceStatus, error) {
	stat := &fencing.FenceStatus{
		NodeID:    nodeID,
		IsFenced:  true,
		Verified:  true,
		Method:    method,
		Status:    "verified",
		FencedAt:  time.Now().UTC(),
	}
	m.statuses[nodeID] = stat
	return stat, nil
}

func (m *mockFencer) Unfence(ctx context.Context, nodeID string) (*fencing.FenceStatus, error) {
	stat := &fencing.FenceStatus{
		NodeID:    nodeID,
		IsFenced:  false,
		Verified:  true,
		Status:    "unfenced",
		FencedAt:  time.Now().UTC(),
	}
	m.statuses[nodeID] = stat
	return stat, nil
}

func (m *mockFencer) IsFenced(ctx context.Context, nodeID string) (*fencing.FenceStatus, error) {
	if s, ok := m.statuses[nodeID]; ok {
		return s, nil
	}
	return &fencing.FenceStatus{NodeID: nodeID, IsFenced: false, Status: "unfenced"}, nil
}

func (m *mockFencer) GetAllStatuses(ctx context.Context) ([]*fencing.FenceStatus, error) {
	var list []*fencing.FenceStatus
	for _, s := range m.statuses {
		list = append(list, s)
	}
	return list, nil
}

func TestFencingHandler_Routes(t *testing.T) {
	mock := &mockFencer{
		statuses: make(map[string]*fencing.FenceStatus),
	}

	h := NewHandler(mock)
	r := chi.NewRouter()
	r.Get("/api/fencing/status", h.GetStatus)
	r.Post("/api/fencing/fence", h.Fence)
	r.Post("/api/fencing/unfence", h.Unfence)

	// 1. GET /api/fencing/status
	req := httptest.NewRequest(http.MethodGet, "/api/fencing/status", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/fencing/status expected 200, got %d", rec.Code)
	}

	// 2. POST /api/fencing/fence
	body, _ := json.Marshal(fencing.FencingRequest{NodeID: "primary-1", Method: fencing.MethodReadOnlyDemote})
	req = httptest.NewRequest(http.MethodPost, "/api/fencing/fence", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("POST /api/fencing/fence expected 200, got %d", rec.Code)
	}

	// 3. POST /api/fencing/unfence
	body, _ = json.Marshal(fencing.FencingRequest{NodeID: "primary-1"})
	req = httptest.NewRequest(http.MethodPost, "/api/fencing/unfence", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("POST /api/fencing/unfence expected 200, got %d", rec.Code)
	}
}
