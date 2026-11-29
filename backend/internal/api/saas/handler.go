package saasapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/recoverx/recoverx/internal/audit"
	"github.com/recoverx/recoverx/internal/middleware"
	"github.com/recoverx/recoverx/internal/saas"
)

// Handler exposes multi-tenant SaaS organization, project, cluster, and node management endpoints.
type Handler struct {
	svc   *saas.Service
	audit audit.AuditLogger
}

func NewHandler(svc *saas.Service, auditLog audit.AuditLogger) *Handler {
	return &Handler{svc: svc, audit: auditLog}
}

func (h *Handler) CreateOrganization(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	org, err := h.svc.CreateOrganization(r.Context(), userID, req.Name, req.Slug)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, org.ID, userID, email, role, "org.create", org.ID, "created organization "+org.Slug)
	writeJSON(w, http.StatusCreated, org)
}

func (h *Handler) ListOrganizations(w http.ResponseWriter, r *http.Request) {
	userID, _, _, _, _ := middleware.ExtractActor(r.Context())
	orgs, err := h.svc.ListUserOrganizations(r.Context(), userID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if orgs == nil {
		orgs = []*saas.Organization{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"organizations": orgs, "count": len(orgs)})
}

func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	orgID := chi.URLParam(r, "orgId")
	members, err := h.svc.ListOrgMembers(r.Context(), orgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if members == nil {
		members = []*saas.OrgMember{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members, "count": len(members)})
}

func (h *Handler) AddOrUpdateMember(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	orgID := chi.URLParam(r, "orgId")
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	member, err := h.svc.AddOrUpdateMember(r.Context(), orgID, req.Email, req.Role)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, orgID, userID, email, role, "org.member.upsert", member.UserID, "assigned role "+member.Role)
	writeJSON(w, http.StatusOK, member)
}

func (h *Handler) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	orgID := chi.URLParam(r, "orgId")
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	inv, err := h.svc.CreateInvitation(r.Context(), orgID, userID, req.Email, req.Role)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, orgID, userID, email, role, "org.invitation.create", inv.Email, "invited as "+inv.Role)
	writeJSON(w, http.StatusCreated, inv)
}

func (h *Handler) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		writeError(w, http.StatusBadRequest, "invitation token is required")
		return
	}
	member, err := h.svc.AcceptInvitation(r.Context(), req.Token, userID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, member.OrganizationID, userID, email, role, "org.invitation.accept", member.OrganizationID, "joined organization as "+member.Role)
	writeJSON(w, http.StatusOK, member)
}

func (h *Handler) CreateProject(w http.ResponseWriter, r *http.Request) {
	userID, email, role, _, _ := middleware.ExtractActor(r.Context())
	orgID := chi.URLParam(r, "orgId")
	var req struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	proj, err := h.svc.CreateProject(r.Context(), orgID, req.Name, req.Slug, req.Description)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, orgID, userID, email, role, "project.create", proj.ID, "created project "+proj.Slug)
	writeJSON(w, http.StatusCreated, proj)
}

func (h *Handler) ListProjects(w http.ResponseWriter, r *http.Request) {
	orgID := chi.URLParam(r, "orgId")
	projects, err := h.svc.ListProjects(r.Context(), orgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if projects == nil {
		projects = []*saas.Project{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projects, "count": len(projects)})
}

func (h *Handler) RegisterCluster(w http.ResponseWriter, r *http.Request) {
	userID, email, role, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	orgID := chi.URLParam(r, "orgId")
	if orgID == "" {
		orgID = strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	}
	if orgID == "" {
		orgID = tokenOrgID
	}
	var req struct {
		ProjectID   string `json:"project_id"`
		ClusterKey  string `json:"cluster_key"`
		Name        string `json:"name"`
		Stanza      string `json:"stanza"`
		Environment string `json:"environment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	cluster, err := h.svc.RegisterCluster(r.Context(), orgID, req.ProjectID, req.ClusterKey, req.Name, req.Stanza, req.Environment)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, orgID, userID, email, role, "cluster.register", cluster.ClusterKey, "registered cluster "+cluster.Name)
	writeJSON(w, http.StatusCreated, cluster)
}

func (h *Handler) ListManagedClusters(w http.ResponseWriter, r *http.Request) {
	_, _, _, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	orgID := chi.URLParam(r, "orgId")
	if orgID == "" {
		orgID = strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	}
	if orgID == "" {
		orgID = tokenOrgID
	}
	clusters, err := h.svc.ListClusters(r.Context(), orgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if clusters == nil {
		clusters = []*saas.ManagedCluster{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusters": clusters, "count": len(clusters)})
}

func (h *Handler) GetManagedCluster(w http.ResponseWriter, r *http.Request) {
	_, _, _, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	clusterID := chi.URLParam(r, "id")
	orgID := strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	if orgID == "" {
		orgID = tokenOrgID
	}
	c, err := h.svc.GetCluster(r.Context(), orgID, clusterID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (h *Handler) UpdateClusterConfig(w http.ResponseWriter, r *http.Request) {
	userID, email, role, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	clusterID := chi.URLParam(r, "id")
	section := chi.URLParam(r, "section")
	orgID := strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	if orgID == "" {
		orgID = tokenOrgID
	}
	var cfg map[string]any
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON configuration payload")
		return
	}
	c, err := h.svc.UpdateClusterConfig(r.Context(), orgID, clusterID, section, cfg)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, c.OrganizationID, userID, email, role, "cluster.config.update", clusterID, "updated "+section+" configuration")
	writeJSON(w, http.StatusOK, c)
}

func (h *Handler) RegisterNode(w http.ResponseWriter, r *http.Request) {
	userID, email, role, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	clusterID := chi.URLParam(r, "id")
	orgID := strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	if orgID == "" {
		orgID = tokenOrgID
	}
	var req saas.RegisterNodeInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	node, err := h.svc.RegisterNode(r.Context(), orgID, clusterID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, node.OrganizationID, userID, email, role, "node.register", node.NodeKey, "registered node "+node.Host)
	writeJSON(w, http.StatusCreated, node)
}

func (h *Handler) ListManagedNodes(w http.ResponseWriter, r *http.Request) {
	_, _, _, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	clusterID := chi.URLParam(r, "id")
	orgID := strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	if orgID == "" {
		orgID = tokenOrgID
	}
	nodes, err := h.svc.ListNodes(r.Context(), orgID, clusterID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if nodes == nil {
		nodes = []*saas.ManagedNode{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "count": len(nodes)})
}

func (h *Handler) UpdateNodeConfig(w http.ResponseWriter, r *http.Request) {
	userID, email, role, tokenOrgID, _ := middleware.ExtractActor(r.Context())
	nodeID := chi.URLParam(r, "nodeId")
	orgID := strings.TrimSpace(r.Header.Get("X-Organization-ID"))
	if orgID == "" {
		orgID = tokenOrgID
	}
	var cfg map[string]any
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON node_config")
		return
	}
	node, err := h.svc.UpdateNodeConfig(r.Context(), orgID, nodeID, cfg)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.log(r, node.OrganizationID, userID, email, role, "node.config.update", node.NodeKey, "updated node configuration")
	writeJSON(w, http.StatusOK, node)
}

func (h *Handler) log(r *http.Request, orgID, userID, actor, role, action, target, details string) {
	if h.audit == nil {
		return
	}
	if actor == "" {
		actor = "system"
	}
	_ = h.audit.Log(r.Context(), &audit.AuditRecord{
		OrganizationID: orgID,
		UserID:         userID,
		Actor:          actor,
		Role:           role,
		Action:         action,
		Target:         target,
		Status:         "success",
		Details:        details,
		IPAddress:      r.RemoteAddr,
	})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, saas.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, saas.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, saas.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, saas.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, saas.ErrInviteExpired):
		writeError(w, http.StatusGone, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
