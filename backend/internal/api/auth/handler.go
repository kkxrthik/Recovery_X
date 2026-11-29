package authapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/audit"
	"github.com/recoverx/recoverx/internal/auth"
	"github.com/recoverx/recoverx/internal/middleware"
)

// Handler exposes SaaS authentication, token refresh, and session management endpoints.
type Handler struct {
	svc   auth.Service
	audit audit.AuditLogger
}

// NewHandler creates a new auth API handler.
func NewHandler(svc auth.Service, auditLog audit.AuditLogger) *Handler {
	return &Handler{svc: svc, audit: auditLog}
}

type registerRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role,omitempty"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Register creates a new user account, assigns default org membership, and returns JWT tokens.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	res, err := h.svc.Register(r.Context(), req.Email, req.Name, req.Password, req.Role, r.RemoteAddr, r.UserAgent())
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrEmailExists) {
			status = http.StatusConflict
		}
		h.logAudit(r, "", req.Email, "", "auth.register", req.Email, "failed", err.Error())
		writeError(w, status, err.Error())
		return
	}

	h.logAudit(r, res.User.ID, res.User.Email, res.User.GlobalRole, "auth.register", res.User.ID, "success", "user registered")
	writeJSON(w, http.StatusCreated, res)
}

// Login authenticates a user and creates an active session with access + refresh tokens.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	res, err := h.svc.Login(r.Context(), req.Email, req.Password, r.RemoteAddr, r.UserAgent())
	if err != nil {
		h.logAudit(r, "", req.Email, "", "auth.login", req.Email, "failed", err.Error())
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	h.logAudit(r, res.User.ID, res.User.Email, res.User.GlobalRole, "auth.login", res.User.ID, "success", "session started")
	writeJSON(w, http.StatusOK, res)
}

// Refresh rotates a refresh token and issues a new access + refresh token pair.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	res, err := h.svc.RefreshWithUser(r.Context(), req.RefreshToken, r.RemoteAddr, r.UserAgent())
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	h.logAudit(r, res.User.ID, res.User.Email, res.User.GlobalRole, "auth.refresh", res.Tokens.SessionID, "success", "token refreshed")
	writeJSON(w, http.StatusOK, res)
}

// Logout revokes the caller's current session.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, sid := middleware.ExtractActor(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := h.svc.Logout(r.Context(), sid, userID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.logAudit(r, userID, email, role, "auth.logout", sid, "success", "session revoked")
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// Me returns the currently authenticated user profile.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, _, _, _, _ := middleware.ExtractActor(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	user, err := h.svc.GetUser(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// ListSessions lists active and recent sessions for the authenticated user.
func (h *Handler) ListSessions(w http.ResponseWriter, r *http.Request) {
	userID, _, _, _, _ := middleware.ExtractActor(r.Context())
	sessions, err := h.svc.ListSessions(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sessions == nil {
		sessions = []*auth.Session{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "count": len(sessions)})
}

// RevokeSession revokes a specific session belonging to the authenticated user.
func (h *Handler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	sid := chi.URLParam(r, "sessionId")
	if err := h.svc.RevokeSession(r.Context(), sid, userID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.logAudit(r, userID, email, role, "auth.session.revoke", sid, "success", "session revoked by user")
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked", "session_id": sid})
}

func (h *Handler) logAudit(r *http.Request, userID, actor, role, action, target, status, details string) {
	if h.audit == nil {
		return
	}
	if actor == "" {
		actor = "anonymous"
	}
	_ = h.audit.Log(r.Context(), &audit.AuditRecord{
		UserID:    userID,
		Actor:     actor,
		Role:      role,
		Action:    action,
		Target:    target,
		Status:    status,
		Details:   details,
		IPAddress: r.RemoteAddr,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
