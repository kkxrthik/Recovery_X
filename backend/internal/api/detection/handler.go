package detection

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/detection"
)

// Handler serves HTTP endpoints for failure detection, state management, and events.
type Handler struct {
	engine detection.Engine
}

// NewHandler creates a new failure detection API handler.
func NewHandler(engine detection.Engine) *Handler {
	return &Handler{engine: engine}
}

// GetEvents handles GET /api/events
func (h *Handler) GetEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	clusterID := r.URL.Query().Get("cluster_id")
	nodeID := r.URL.Query().Get("node_id")
	eventType := r.URL.Query().Get("event_type")
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	limit := 50
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}
	offset := 0
	if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
		offset = o
	}

	filter := detection.EventFilter{
		ClusterID: clusterID,
		NodeID:    nodeID,
		EventType: detection.EventType(eventType),
		Limit:     limit,
		Offset:    offset,
	}

	events, err := h.engine.GetEvents(r.Context(), filter)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	if events == nil {
		events = make([]*detection.FailureEvent, 0)
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"events": events,
		"count":  len(events),
		"limit":  limit,
		"offset": offset,
	})
}

// GetEventByID handles GET /api/events/{id}
func (h *Handler) GetEventByID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	id := chi.URLParam(r, "id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "event id is required"})
		return
	}

	ev, err := h.engine.GetEventByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, detection.ErrEventNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ev)
}

// GetNodeState handles GET /api/nodes/{id}/state
func (h *Handler) GetNodeState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	id := chi.URLParam(r, "id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	state, err := h.engine.GetNodeState(r.Context(), id)
	if err != nil {
		if errors.Is(err, detection.ErrNodeNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(state)
}

// GetClusterFailures handles GET /api/clusters/{id}/failures
func (h *Handler) GetClusterFailures(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}

	summary, err := h.engine.GetClusterFailures(r.Context(), clusterID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(summary)
}

// GetFailoverEligibility handles GET /api/clusters/{id}/failover-eligibility
func (h *Handler) GetFailoverEligibility(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}

	report, err := h.engine.EvaluateFailoverEligibility(r.Context(), clusterID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(report)
}

// MaintenanceRequest represents the body for POST /api/nodes/{id}/maintenance
type MaintenanceRequest struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason"`
}

// SetMaintenance handles POST /api/nodes/{id}/maintenance
func (h *Handler) SetMaintenance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "failure detection engine not initialized"})
		return
	}

	id := chi.URLParam(r, "id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	var req MaintenanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid request payload: " + err.Error()})
		return
	}

	reason := req.Reason
	if reason == "" {
		reason = "operator initiated maintenance"
	}

	updated, err := h.engine.SetMaintenance(r.Context(), id, req.Enabled, reason)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(updated)
}
