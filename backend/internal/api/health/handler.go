package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Pool abstracts the database ping check to allow mocking in tests.
type Pool interface {
	Ping(ctx context.Context) error
}

// Handler handles health check requests.
type Handler struct {
	pg      Pool
	version string
}

// NewHandler creates a new health handler.
func NewHandler(pg Pool) *Handler {
	return &Handler{
		pg:      pg,
		version: "0.1.0",
	}
}

// Response defines the health check response payload.
type Response struct {
	Status    string `json:"status"`
	Version   string `json:"version"`
	DB        string `json:"db"`
	Timestamp string `json:"timestamp"`
}

// Health checks database connectivity and returns system status.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	dbStatus := "connected"
	httpCode := http.StatusOK

	if h.pg == nil || h.pg.Ping(r.Context()) != nil {
		status = "degraded"
		dbStatus = "unreachable"
		httpCode = http.StatusServiceUnavailable
	}

	resp := Response{
		Status:    status,
		Version:   h.version,
		DB:        dbStatus,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpCode)
	_ = json.NewEncoder(w).Encode(resp)
}
