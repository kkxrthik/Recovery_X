package coordination

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/recoverx/recoverx/internal/coordination"
)

// Handler serves HTTP endpoints for distributed coordination and leader election.
type Handler struct {
	coord coordination.Coordinator
}

// NewHandler creates a new coordination API handler.
func NewHandler(coord coordination.Coordinator) *Handler {
	return &Handler{coord: coord}
}

// GetLeader handles GET /api/coordination/leader
func (h *Handler) GetLeader(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.coord == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "coordination engine not initialized"})
		return
	}

	leader, err := h.coord.GetLeader(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(leader)
}

// GetStatus handles GET /api/coordination/status
func (h *Handler) GetStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.coord == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "coordination engine not initialized"})
		return
	}

	status, err := h.coord.GetStatus(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(status)
}

// GetEvents handles GET /api/coordination/events
func (h *Handler) GetEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.coord == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "coordination engine not initialized"})
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	events, err := h.coord.GetEvents(r.Context(), limit)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	if events == nil {
		events = make([]*coordination.CoordinationEvent, 0)
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"events": events,
		"count":  len(events),
		"limit":  limit,
	})
}
