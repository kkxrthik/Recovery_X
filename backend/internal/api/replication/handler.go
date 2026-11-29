package replication

import (
	"encoding/json"
	"net/http"

	"github.com/recoverx/recoverx/internal/replication"
)

// Handler handles replication-related API endpoints.
type Handler struct {
	monitor replication.ReplicationMonitor
}

// NewHandler creates a new replication API handler.
func NewHandler(monitor replication.ReplicationMonitor) *Handler {
	return &Handler{monitor: monitor}
}

// Overview returns the cluster replication status overview.
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.monitor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "replication monitor not initialized"})
		return
	}

	overview, err := h.monitor.GetOverview(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(overview)
}

// Lag returns replication lag for a specific node query parameter.
func (h *Handler) Lag(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.monitor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "replication monitor not initialized"})
		return
	}

	nodeID := r.URL.Query().Get("node")
	if nodeID == "" {
		// Return overview replicas list if node is omitted
		overview, err := h.monitor.GetOverview(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"replicas": overview.Replicas})
		return
	}

	lag, err := h.monitor.GetLag(r.Context(), nodeID)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(lag)
}

// Slots returns physical replication slots on the primary.
func (h *Handler) Slots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.monitor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "replication monitor not initialized"})
		return
	}

	slots, err := h.monitor.GetSlots(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"slots": slots,
		"count": len(slots),
	})
}

// Desync checks if a specific replica has fallen out of sync.
func (h *Handler) Desync(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.monitor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "replication monitor not initialized"})
		return
	}

	nodeID := r.URL.Query().Get("node")
	if nodeID == "" {
		nodeID = "replica1"
	}
	slotName := r.URL.Query().Get("slot")
	if slotName == "" {
		slotName = nodeID + "_slot"
	}

	report, err := h.monitor.CheckDesync(r.Context(), nodeID, slotName)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(report)
}
