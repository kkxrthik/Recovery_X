package platformapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/recoverx/recoverx/internal/audit"
	"github.com/recoverx/recoverx/internal/middleware"
	"github.com/recoverx/recoverx/internal/notifications"
	"github.com/recoverx/recoverx/internal/reliability"
)

// Handler serves RTO/RPO analytics, chaos test results, notifications, and audit history APIs.
type Handler struct {
	pool     *pgxpool.Pool
	bench    reliability.ReliabilityBenchmarker
	audit    audit.AuditLogger
	notifier notifications.Notifier
}

func NewHandler(pool *pgxpool.Pool, bench reliability.ReliabilityBenchmarker, auditLog audit.AuditLogger, notifier notifications.Notifier) *Handler {
	return &Handler{pool: pool, bench: bench, audit: auditLog, notifier: notifier}
}

func (h *Handler) GetRTORPOAnalytics(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	analytics, err := h.bench.GetAnalytics(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slo, _ := h.bench.GetSLO(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"analytics": analytics,
		"slo":       slo,
	})
}

func (h *Handler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	_, _, _, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	orgID := strings.TrimSpace(r.URL.Query().Get("organization_id"))
	if orgID == "" {
		orgID = strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	}
	if orgID == "" {
		orgID = tokenOrgID
	}

	limit := 100
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	records, err := h.audit.Query(r.Context(), audit.QueryFilter{
		OrganizationID: orgID,
		Actor:          r.URL.Query().Get("actor"),
		Action:         r.URL.Query().Get("action"),
		Limit:          limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if records == nil {
		records = []*audit.AuditRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records, "count": len(records)})
}

func (h *Handler) ExportAuditLogs(w http.ResponseWriter, r *http.Request) {
	_, _, _, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename=recoverx-audit.csv")
	_ = h.audit.Export(r.Context(), audit.QueryFilter{
		OrganizationID: tokenOrgID,
		Limit:          500,
	}, w)
}

type ChaosResult struct {
	ID          string         `json:"id"`
	ClusterID   string         `json:"cluster_id"`
	Scenario    string         `json:"scenario"`
	Status      string         `json:"status"`
	Summary     string         `json:"summary"`
	Details     map[string]any `json:"details"`
	StartedAt   time.Time      `json:"started_at"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
}

func (h *Handler) ListChaosResults(w http.ResponseWriter, r *http.Request) {
	clusterID := chi.URLParam(r, "id")
	if h.pool == nil {
		writeJSON(w, http.StatusOK, map[string]any{"results": []ChaosResult{}, "count": 0})
		return
	}
	rows, err := h.pool.Query(r.Context(), `
		SELECT id::text, cluster_id, scenario, status, summary, details, started_at, completed_at
		FROM recoverx.chaos_results
		WHERE ($1 = '' OR cluster_id = $1)
		ORDER BY started_at DESC
		LIMIT 50
	`, clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	var results []ChaosResult
	for rows.Next() {
		var cr ChaosResult
		var raw []byte
		if err := rows.Scan(&cr.ID, &cr.ClusterID, &cr.Scenario, &cr.Status, &cr.Summary, &raw, &cr.StartedAt, &cr.CompletedAt); err == nil {
			_ = json.Unmarshal(raw, &cr.Details)
			results = append(results, cr)
		}
	}
	if results == nil {
		results = []ChaosResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "count": len(results)})
}

func (h *Handler) RecordChaosResult(w http.ResponseWriter, r *http.Request) {
	userID, email, role, orgID, _ := middleware.ExtractActor(r.Context())
	clusterID := chi.URLParam(r, "id")
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	var req struct {
		Scenario string         `json:"scenario"`
		Status   string         `json:"status"`
		Summary  string         `json:"summary"`
		Details  map[string]any `json:"details"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Scenario) == "" {
		writeError(w, http.StatusBadRequest, "scenario is required")
		return
	}
	if req.Status == "" {
		req.Status = "passed"
	}
	if req.Details == nil {
		req.Details = map[string]any{}
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	raw, _ := json.Marshal(req.Details)
	if h.pool != nil {
		var orgPtr *string
		if _, err := uuid.Parse(orgID); err == nil {
			orgPtr = &orgID
		}
		_, err := h.pool.Exec(r.Context(), `
			INSERT INTO recoverx.chaos_results (id, cluster_id, organization_id, scenario, status, summary, details, started_at, completed_at)
			VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, $7::jsonb, $8, $8)
		`, id, clusterID, orgPtr, req.Scenario, req.Status, req.Summary, string(raw), now)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if h.audit != nil {
		_ = h.audit.Log(r.Context(), &audit.AuditRecord{
			OrganizationID: orgID,
			UserID:         userID,
			Actor:          email,
			Role:           role,
			Action:         "chaos.record",
			Target:         clusterID,
			Status:         "success",
			Details:        "recorded chaos scenario " + req.Scenario,
			IPAddress:      r.RemoteAddr,
		})
	}
	writeJSON(w, http.StatusCreated, ChaosResult{
		ID:          id,
		ClusterID:   clusterID,
		Scenario:    req.Scenario,
		Status:      req.Status,
		Summary:     req.Summary,
		Details:     req.Details,
		StartedAt:   now,
		CompletedAt: &now,
	})
}

func (h *Handler) ListNotifications(w http.ResponseWriter, r *http.Request) {
	if h.notifier == nil {
		writeJSON(w, http.StatusOK, map[string]any{"notifications": []any{}, "count": 0})
		return
	}
	items := h.notifier.Recent(25)
	writeJSON(w, http.StatusOK, map[string]any{"notifications": items, "count": len(items)})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
