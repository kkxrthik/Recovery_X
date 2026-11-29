package monitoring

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/monitoring"
)

// Handler handles monitoring, WAL intelligence, and cluster status HTTP requests.
type Handler struct {
	engine monitoring.Engine
}

// NewHandler creates a new monitoring HTTP handler.
func NewHandler(engine monitoring.Engine) *Handler {
	return &Handler{engine: engine}
}

// GetClusters handles GET /api/clusters
func (h *Handler) GetClusters(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	overview, err := h.engine.GetClusterOverview(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"clusters": []*monitoring.ClusterOverview{overview},
		"count":    1,
	})
}

// GetClusterHealth handles GET /api/clusters/{id}/health
func (h *Handler) GetClusterHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "default"
	}

	health, err := h.engine.GetClusterHealth(r.Context(), clusterID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(health)
}

// GetNodes handles GET /api/nodes
func (h *Handler) GetNodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	nodes, err := h.engine.GetNodesMetrics(r.Context())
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

// GetNodeHealth handles GET /api/nodes/{id}/health
func (h *Handler) GetNodeHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	nodeID := chi.URLParam(r, "id")
	if nodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	health, err := h.engine.GetNodeHealth(r.Context(), nodeID)
	if err != nil {
		if errors.Is(err, monitoring.ErrNodeNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(health)
}

// GetNodeReplication handles GET /api/nodes/{id}/replication
func (h *Handler) GetNodeReplication(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	nodeID := chi.URLParam(r, "id")
	if nodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	repl, err := h.engine.GetNodeReplication(r.Context(), nodeID)
	if err != nil {
		if errors.Is(err, monitoring.ErrNodeNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(repl)
}

// GetNodeWAL handles GET /api/nodes/{id}/wal
func (h *Handler) GetNodeWAL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	nodeID := chi.URLParam(r, "id")
	if nodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "node id is required"})
		return
	}

	walMetrics, err := h.engine.GetNodeWAL(r.Context(), nodeID)
	if err != nil {
		if errors.Is(err, monitoring.ErrNodeNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(walMetrics)
}

// GetBackups handles GET /api/backups
func (h *Handler) GetBackups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	backups, err := h.engine.GetBackups(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(backups)
}

// GetBackupByID handles GET /api/backups/{id}
func (h *Handler) GetBackupByID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.engine == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "monitoring engine not initialized"})
		return
	}

	id := chi.URLParam(r, "id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "backup id is required"})
		return
	}

	bkp, err := h.engine.GetBackupByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, monitoring.ErrBackupNotFound) {
			w.WriteHeader(http.StatusNotFound)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(bkp)
}
