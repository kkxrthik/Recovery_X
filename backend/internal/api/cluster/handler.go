package cluster

import (
	"encoding/json"
	"net/http"

	"github.com/recoverx/recoverx/internal/cluster"
)

// Handler handles cluster-related API endpoints.
type Handler struct {
	manager cluster.ClusterManager
}

// NewHandler creates a new cluster API handler.
func NewHandler(manager cluster.ClusterManager) *Handler {
	return &Handler{manager: manager}
}

// Topology returns the current cluster topology.
func (h *Handler) Topology(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "cluster manager not initialized"})
		return
	}

	topo, err := h.manager.GetTopology(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(topo)
}

// Nodes returns all nodes in the cluster.
func (h *Handler) Nodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "cluster manager not initialized"})
		return
	}

	nodes, err := h.manager.GetNodes(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"nodes": nodes,
		"count": len(nodes),
	})
}
