package failoverapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/recoverx/recoverx/internal/failover"
	"github.com/recoverx/recoverx/internal/middleware"
)

// Handler exposes all Prompt 6 failover endpoints.
type Handler struct {
	engine failover.Engine
}

// NewHandler creates a new failover API handler.
func NewHandler(engine failover.Engine) *Handler {
	return &Handler{engine: engine}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// ─── GET /api/failovers ───────────────────────────────────────────────────────

// ListFailovers returns recent failover events for the cluster.
func (h *Handler) ListFailovers(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("cluster_id")
	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if n, err := strconv.Atoi(limitStr); err == nil && n > 0 {
		limit = n
	}

	events, err := h.engine.ListFailovers(r.Context(), clusterID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if events == nil {
		events = []*failover.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count":  len(events),
		"events": events,
	})
}

// ─── GET /api/failovers/{id} ──────────────────────────────────────────────────

// GetFailover returns a single failover event with full transition log.
func (h *Handler) GetFailover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ev, err := h.engine.GetFailover(r.Context(), id)
	if err != nil {
		if err == failover.ErrNotFound {
			writeError(w, http.StatusNotFound, "failover not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

// ─── POST /api/clusters/{id}/failover ────────────────────────────────────────

// TriggerManualFailover initiates a manually-requested failover.
// Protected by JWT RBAC (admin/operator role) and explicit confirm:true confirmation gate.
func (h *Handler) TriggerManualFailover(w http.ResponseWriter, r *http.Request) {
	if h.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "failover engine not initialized")
		return
	}

	// RBAC check from JWT claims (when middleware.RequireAuth is active)
	if claims, ok := r.Context().Value(middleware.ClaimsContextKey).(jwt.MapClaims); ok {
		role, _ := claims["role"].(string)
		upper := strings.ToUpper(strings.TrimSpace(role))
		if upper != "ADMIN" && upper != "OPERATOR" {
			writeError(w, http.StatusForbidden, "insufficient RBAC permissions: requires ADMIN or OPERATOR role")
			return
		}
	}

	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}

	var req failover.ManualFailoverRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// RBAC Confirmation Gate: operator must explicitly set confirm:true
	if !req.Confirm {
		writeError(w, http.StatusBadRequest,
			"manual failover requires confirm:true in request body. "+
				"This is a destructive operation. Set confirm:true to proceed.")
		return
	}

	if req.Reason == "" {
		writeError(w, http.StatusBadRequest, "reason is required for manual failover")
		return
	}

	// Determine old primary from cluster metadata
	oldPrimaryID := "primary-1"
	cp, err := h.engine.GetClusterPrimary(r.Context(), clusterID)
	if err == nil && cp != nil {
		oldPrimaryID = cp.PrimaryNodeID
	}

	ev, err := h.engine.TriggerManual(r.Context(), clusterID, oldPrimaryID, req.TargetReplicaID, req.Reason)
	if err != nil {
		status := http.StatusInternalServerError
		switch err {
		case failover.ErrFailoverInProgress:
			status = http.StatusConflict
		case failover.ErrNoEligibleReplica:
			status = http.StatusServiceUnavailable
		case failover.ErrNoLeadership, failover.ErrNoQuorum:
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, ev)
}

// ─── GET /api/clusters/{id}/primary ──────────────────────────────────────────

// GetClusterPrimary returns the current authoritative primary for the cluster.
func (h *Handler) GetClusterPrimary(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	cp, err := h.engine.GetClusterPrimary(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster primary not found")
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

// ─── GET /api/clusters/{id}/topology ─────────────────────────────────────────

// GetTopology returns the full cluster topology including primary and all replicas.
func (h *Handler) GetTopology(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	topology, err := h.engine.GetTopology(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, topology)
}
