package backup

import (
	"encoding/json"
	"net/http"

	"github.com/recoverx/recoverx/internal/backup"
)

// Handler handles backup-related API endpoints.
type Handler struct {
	manager backup.BackupManager
}

// NewHandler creates a new backup API handler.
func NewHandler(manager backup.BackupManager) *Handler {
	return &Handler{manager: manager}
}

// List returns all recorded backups.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "backup manager not initialized"})
		return
	}

	backups, err := h.manager.ListBackups(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"backups": backups,
		"count":   len(backups),
	})
}

// CreateRequest represents payload to trigger a backup.
type CreateRequest struct {
	Type backup.BackupType `json:"type"`
}

// Create triggers a new backup (full, diff, or incr).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "backup manager not initialized"})
		return
	}

	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.Type = backup.BackupFull
	}
	if req.Type == "" {
		req.Type = backup.BackupFull
	}

	meta, err := h.manager.CreateBackup(r.Context(), req.Type)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(meta)
}

// Integrity verifies pgBackRest backup repository integrity.
func (h *Handler) Integrity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "backup manager not initialized"})
		return
	}

	report, err := h.manager.VerifyIntegrity(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(report)
}

// ArchiveStatus returns pg_stat_archiver metrics.
func (h *Handler) ArchiveStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.manager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "backup manager not initialized"})
		return
	}

	status, err := h.manager.GetArchiveStatus(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(status)
}
