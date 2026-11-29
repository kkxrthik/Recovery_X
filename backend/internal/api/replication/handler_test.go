package replication_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apirepl "github.com/recoverx/recoverx/internal/api/replication"
	"github.com/recoverx/recoverx/internal/replication"
)

type mockReplicationMonitor struct {
	overview *replication.ClusterReplicationOverview
	lag      *replication.LagStatus
	slots    []*replication.SlotInfo
	desync   *replication.DesyncReport
	err      error
}

func (m *mockReplicationMonitor) GetLag(ctx context.Context, nodeID string) (*replication.LagStatus, error) {
	return m.lag, m.err
}

func (m *mockReplicationMonitor) GetSlots(ctx context.Context) ([]*replication.SlotInfo, error) {
	return m.slots, m.err
}

func (m *mockReplicationMonitor) StreamStatus(ctx context.Context, nodeID string) (*replication.StreamStatus, error) {
	return nil, m.err
}

func (m *mockReplicationMonitor) GetOverview(ctx context.Context) (*replication.ClusterReplicationOverview, error) {
	return m.overview, m.err
}

func (m *mockReplicationMonitor) CheckDesync(ctx context.Context, nodeID string, slotName string) (*replication.DesyncReport, error) {
	return m.desync, m.err
}

func TestReplicationHandler_Overview(t *testing.T) {
	mockMon := &mockReplicationMonitor{
		overview: &replication.ClusterReplicationOverview{
			PrimaryLSN: "0/3000000",
			InRecovery: false,
			Replicas: []*replication.LagStatus{
				{
					NodeID:          "replica1",
					ApplicationName: "replica1",
					SyncState:       "sync",
					LagBytes:        0,
					LagDuration:     10 * time.Millisecond,
					LastReplayLSN:   "0/3000000",
				},
				{
					NodeID:          "replica2",
					ApplicationName: "replica2",
					SyncState:       "potential",
					LagBytes:        64,
					LagDuration:     25 * time.Millisecond,
					LastReplayLSN:   "0/2FFFFC0",
				},
			},
			CheckedAt: time.Now().UTC(),
		},
	}

	h := apirepl.NewHandler(mockMon)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/replication/overview", nil)
	rr := httptest.NewRecorder()

	h.Overview(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp replication.ClusterReplicationOverview
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.PrimaryLSN != "0/3000000" {
		t.Errorf("expected primary LSN 0/3000000, got %s", resp.PrimaryLSN)
	}
	if len(resp.Replicas) != 2 {
		t.Errorf("expected 2 replicas, got %d", len(resp.Replicas))
	}
}

func TestReplicationHandler_Slots(t *testing.T) {
	mockMon := &mockReplicationMonitor{
		slots: []*replication.SlotInfo{
			{SlotName: "replica1_slot", SlotType: "physical", Active: true, RestartLSN: "0/3000000", WALStatus: "normal"},
			{SlotName: "replica2_slot", SlotType: "physical", Active: true, RestartLSN: "0/2FFFFC0", WALStatus: "normal"},
		},
	}

	h := apirepl.NewHandler(mockMon)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/replication/slots", nil)
	rr := httptest.NewRecorder()

	h.Slots(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp struct {
		Slots []*replication.SlotInfo `json:"slots"`
		Count int                     `json:"count"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Count != 2 {
		t.Errorf("expected count 2, got %d", resp.Count)
	}
}

func TestReplicationHandler_Desync(t *testing.T) {
	mockMon := &mockReplicationMonitor{
		desync: &replication.DesyncReport{
			NodeID:      "replica1",
			NeedsResync: false,
			Reason:      "Replication is streaming normally",
			SlotActive:  true,
			WALStatus:   "normal",
		},
	}

	h := apirepl.NewHandler(mockMon)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/replication/desync?node=replica1&slot=replica1_slot", nil)
	rr := httptest.NewRecorder()

	h.Desync(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var report replication.DesyncReport
	if err := json.NewDecoder(rr.Body).Decode(&report); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if report.NeedsResync {
		t.Errorf("expected NeedsResync false, got true")
	}
}
