package fencing

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/fencing"
)

// Handler serves HTTP endpoints for node fencing and verification.
type Handler struct {
	fencer fencing.FencingManager
}

// NewHandler creates a new fencing API handler.
func NewHandler(fencer fencing.FencingManager) *Handler {
	return &Handler{fencer: fencer}
}

// GetStatus handles GET /api/fencing/status
func (h *Handler) GetStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.fencer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "fencing manager not initialized"})
		return
	}

	nodeID := r.URL.Query().Get("node_id")
	if nodeID != "" {
		stat, err := h.fencer.IsFenced(r.Context(), nodeID)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(stat)
		return
	}

	all, err := h.fencer.GetAllStatuses(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	if all == nil {
		all = make([]*fencing.FenceStatus, 0)
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"nodes": all,
		"count": len(all),
	})
}

// GetNodeStatus handles GET /api/fencing/status/{id}
func (h *Handler) GetNodeStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.fencer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "fencing manager not initialized"})
		return
	}

	nodeID := chi.URLParam(r, "id")
	if nodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	stat, err := h.fencer.IsFenced(r.Context(), nodeID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stat)
}

// Fence handles POST /api/fencing/fence
func (h *Handler) Fence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.fencer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "fencing manager not initialized"})
		return
	}

	var req fencing.FencingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid request body: " + err.Error()})
		return
	}

	if req.NodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node_id is required"})
		return
	}

	stat, err := h.fencer.Fence(r.Context(), req.NodeID, req.Method)
	if err != nil {
		w.WriteHeader(http.StatusPreconditionFailed) // Fencing unverified / fail closed
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":  err.Error(),
			"status": stat,
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stat)
}

// Unfence handles POST /api/fencing/unfence
func (h *Handler) Unfence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.fencer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "fencing manager not initialized"})
		return
	}

	var req fencing.FencingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid request body: " + err.Error()})
		return
	}

	if req.NodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node_id is required"})
		return
	}

	stat, err := h.fencer.Unfence(r.Context(), req.NodeID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stat)
}
