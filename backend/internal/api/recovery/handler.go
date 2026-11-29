package recoveryapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"

	"github.com/recoverx/recoverx/internal/consistency"
	"github.com/recoverx/recoverx/internal/failover"
	"github.com/recoverx/recoverx/internal/middleware"
	"github.com/recoverx/recoverx/internal/pitr"
	"github.com/recoverx/recoverx/internal/recovery"
)

// Handler exposes Prompt 7 Recovery, PITR, Recovery Points, and Consistency APIs.
type Handler struct {
	engine      recovery.Engine
	pitrMgr     pitr.PITRManager
	verifier    consistency.Verifier
	failoverEng failover.Engine
}

// NewHandler creates a new recovery API handler.
func NewHandler(
	engine recovery.Engine,
	pitrMgr pitr.PITRManager,
	verifier consistency.Verifier,
	failoverEng failover.Engine,
) *Handler {
	return &Handler{
		engine:      engine,
		pitrMgr:     pitrMgr,
		verifier:    verifier,
		failoverEng: failoverEng,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func checkOperatorRBAC(r *http.Request) bool {
	if claims, ok := r.Context().Value(middleware.ClaimsContextKey).(jwt.MapClaims); ok {
		role, _ := claims["role"].(string)
		upper := strings.ToUpper(strings.TrimSpace(role))
		return upper == "ADMIN" || upper == "OPERATOR"
	}
	return true
}

// GET /api/recovery
func (h *Handler) ListRecoveries(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("cluster_id")
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = n
	}
	ops, err := h.engine.ListRecoveries(r.Context(), clusterID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ops == nil {
		ops = []*recovery.Operation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count":      len(ops),
		"operations": ops,
	})
}

// GET /api/recovery/{id}
func (h *Handler) GetRecovery(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	op, err := h.engine.GetRecovery(r.Context(), id)
	if err != nil {
		if errors.Is(err, recovery.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recovery operation not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, op)
}

// POST /api/clusters/{id}/recovery
func (h *Handler) TriggerRecovery(w http.ResponseWriter, r *http.Request) {
	if h.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "recovery engine not initialized")
		return
	}
	if !checkOperatorRBAC(r) {
		writeError(w, http.StatusForbidden, "insufficient RBAC permissions: requires admin or operator role")
		return
	}
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}

	var req recovery.RecoveryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	op, err := h.engine.TriggerRecovery(r.Context(), clusterID, req, "operator")
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, recovery.ErrRecoveryInProgress) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, op)
}

// POST /api/clusters/{id}/pitr
func (h *Handler) TriggerPITR(w http.ResponseWriter, r *http.Request) {
	if h.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "recovery engine not initialized")
		return
	}
	if !checkOperatorRBAC(r) {
		writeError(w, http.StatusForbidden, "insufficient RBAC permissions: requires admin or operator role")
		return
	}
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}

	var req pitr.PITRRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	op, err := h.engine.TriggerPITR(r.Context(), clusterID, req, "operator")
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, recovery.ErrRecoveryInProgress):
			status = http.StatusConflict
		case errors.Is(err, pitr.ErrProductionOverwriteForbidden):
			status = http.StatusForbidden
		case errors.Is(err, pitr.ErrNoBackupsAvailable), errors.Is(err, pitr.ErrMissingWALArchive):
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, op)
}

// GET /api/clusters/{id}/recovery-points
func (h *Handler) GetRecoveryPoints(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	if h.pitrMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "PITR manager not initialized")
		return
	}
	points, err := h.pitrMgr.GetRecoveryPoints(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, points)
}

// GET /api/clusters/{id}/consistency
func (h *Handler) GetConsistency(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	if h.verifier == nil {
		writeError(w, http.StatusServiceUnavailable, "consistency verifier not initialized")
		return
	}

	primaryHost := "postgres-primary"
	replicaHosts := []string{"postgres-replica1", "postgres-replica2"}
	if h.failoverEng != nil {
		if topo, err := h.failoverEng.GetTopology(r.Context(), clusterID); err == nil && topo != nil && topo.Primary != nil {
			primaryHost = topo.Primary.Host
			var rHosts []string
			for _, rep := range topo.Replicas {
				if rep.Host != "" && rep.Host != primaryHost {
					rHosts = append(rHosts, rep.Host)
				}
			}
			replicaHosts = rHosts
		}
	}

	report, err := h.verifier.VerifyCluster(r.Context(), clusterID, primaryHost, replicaHosts, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
