package saas

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/recoverx/recoverx/internal/auth"
	"github.com/recoverx/recoverx/internal/security"
)

var (
	ErrNotFound         = errors.New("resource not found")
	ErrForbidden        = errors.New("access denied")
	ErrConflict         = errors.New("resource already exists")
	ErrInvalidInput     = errors.New("invalid input")
	ErrInviteExpired    = errors.New("invitation has expired or was already accepted")
)

type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedBy string    `json:"created_by,omitempty"`
	Role      string    `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type OrgMember struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	UserID         string    `json:"user_id"`
	Email          string    `json:"email"`
	Name           string    `json:"name"`
	Role           string    `json:"role"`
	CreatedAt      time.Time `json:"created_at"`
}

type Invitation struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id"`
	Email          string     `json:"email"`
	Role           string     `json:"role"`
	Token          string     `json:"token"`
	AcceptedAt     *time.Time `json:"accepted_at,omitempty"`
	ExpiresAt      time.Time  `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

type Project struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	Name           string    `json:"name"`
	Slug           string    `json:"slug"`
	Description    string    `json:"description"`
	CreatedAt      time.Time `json:"created_at"`
}

type ManagedCluster struct {
	ID                     string         `json:"id"`
	OrganizationID         string         `json:"organization_id"`
	ProjectID              string         `json:"project_id"`
	ClusterKey             string         `json:"cluster_key"`
	Name                   string         `json:"name"`
	Stanza                 string         `json:"stanza"`
	Environment            string         `json:"environment"`
	Status                 string         `json:"status"`
	MonitoringConfig       map[string]any `json:"monitoring_config"`
	FailureDetectionConfig map[string]any `json:"failure_detection_config"`
	BackupConfig           map[string]any `json:"backup_config"`
	WALArchivingConfig     map[string]any `json:"wal_archiving_config"`
	ReplicationConfig      map[string]any `json:"replication_config"`
	RecoveryPolicy         map[string]any `json:"recovery_policy"`
	FailoverPolicy         map[string]any `json:"failover_policy"`
	NotificationConfig     map[string]any `json:"notification_config"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
}

// ManagedNode represents a PostgreSQL node. Plaintext passwords and encrypted blobs
// are NEVER serialized in JSON responses.
type ManagedNode struct {
	ID             string         `json:"id"`
	ClusterID      string         `json:"cluster_id"`
	OrganizationID string         `json:"organization_id"`
	NodeKey        string         `json:"node_key"`
	Name           string         `json:"name"`
	Role           string         `json:"role"`
	Host           string         `json:"host"`
	Port           int            `json:"port"`
	Status         string         `json:"status"`
	DBUser         string         `json:"db_user"`
	HasCredentials bool           `json:"has_credentials"`
	NodeConfig     map[string]any `json:"node_config"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// Service manages multi-tenant organizations, projects, clusters, nodes, and infrastructure settings.
type Service struct {
	pool    *pgxpool.Pool
	secrets security.SecretsProvider
}

func NewService(pool *pgxpool.Pool, secrets security.SecretsProvider) *Service {
	return &Service{pool: pool, secrets: secrets}
}

// CheckOrgMembership implements middleware.OrgAccessChecker.
func (s *Service) CheckOrgMembership(ctx context.Context, userID, orgID string) (string, bool, error) {
	if s.pool == nil {
		return "", false, errors.New("pool not initialized")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return "", false, err
	}
	if _, err := uuid.Parse(orgID); err != nil {
		return "", false, nil
	}
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT role FROM recoverx.organization_members
		WHERE user_id = $1::uuid AND organization_id = $2::uuid
	`, userID, orgID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

// ResolveClusterOrg implements middleware.ClusterOrgResolver.
func (s *Service) ResolveClusterOrg(ctx context.Context, clusterIDOrKey string) (string, error) {
	if s.pool == nil {
		return "", errors.New("pool not initialized")
	}
	var orgID string
	err := s.pool.QueryRow(ctx, `
		SELECT organization_id::text FROM recoverx.managed_clusters
		WHERE cluster_key = $1 OR id::text = $1
		LIMIT 1
	`, clusterIDOrKey).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return orgID, err
}

// ─── Organizations & Memberships ──────────────────────────────────────────────

func (s *Service) CreateOrganization(ctx context.Context, userID, name, slug string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: organization name is required", ErrInvalidInput)
	}
	cleanSlug, err := security.ValidateSlug(slug)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	orgID := uuid.NewString()
	now := time.Now().UTC()

	var createdBy *string
	if _, err := uuid.Parse(userID); err == nil {
		createdBy = &userID
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.organizations (id, name, slug, created_by, created_at, updated_at)
		VALUES ($1::uuid, $2, $3, $4::uuid, $5, $5)
	`, orgID, name, cleanSlug, createdBy, now)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			return nil, fmt.Errorf("%w: organization slug already exists", ErrConflict)
		}
		return nil, err
	}

	if createdBy != nil {
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO recoverx.organization_members (organization_id, user_id, role)
			VALUES ($1::uuid, $2::uuid, $3)
			ON CONFLICT (organization_id, user_id) DO NOTHING
		`, orgID, userID, auth.RoleAdmin)
	}

	return &Organization{
		ID:        orgID,
		Name:      name,
		Slug:      cleanSlug,
		CreatedBy: userID,
		Role:      auth.RoleAdmin,
		CreatedAt: now,
	}, nil
}

func (s *Service) ListUserOrganizations(ctx context.Context, userID string) ([]*Organization, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.id::text, o.name, o.slug, COALESCE(o.created_by::text, ''), m.role, o.created_at
		FROM recoverx.organizations o
		JOIN recoverx.organization_members m ON m.organization_id = o.id
		WHERE m.user_id = $1::uuid
		ORDER BY o.created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Organization
	for rows.Next() {
		var o Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.CreatedBy, &o.Role, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &o)
	}
	return out, nil
}

func (s *Service) ListOrgMembers(ctx context.Context, orgID string) ([]*OrgMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.id::text, m.organization_id::text, m.user_id::text, u.email, u.name, m.role, m.created_at
		FROM recoverx.organization_members m
		JOIN recoverx.users u ON u.id = m.user_id
		WHERE m.organization_id = $1::uuid
		ORDER BY m.created_at ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*OrgMember
	for rows.Next() {
		var m OrgMember
		if err := rows.Scan(&m.ID, &m.OrganizationID, &m.UserID, &m.Email, &m.Name, &m.Role, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, nil
}

func (s *Service) AddOrUpdateMember(ctx context.Context, orgID, email, role string) (*OrgMember, error) {
	cleanEmail, err := security.ValidateEmail(email)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	normRole := auth.NormalizeRole(role)
	if normRole == "" {
		return nil, fmt.Errorf("%w: role must be ADMIN, OPERATOR, or VIEWER", ErrInvalidInput)
	}

	var userID, userName string
	err = s.pool.QueryRow(ctx, `SELECT id::text, name FROM recoverx.users WHERE email = $1`, cleanEmail).Scan(&userID, &userName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: user not found", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}

	var memberID string
	var createdAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO recoverx.organization_members (organization_id, user_id, role)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (organization_id, user_id) DO UPDATE SET role = EXCLUDED.role
		RETURNING id::text, created_at
	`, orgID, userID, normRole).Scan(&memberID, &createdAt)
	if err != nil {
		return nil, err
	}
	return &OrgMember{
		ID:             memberID,
		OrganizationID: orgID,
		UserID:         userID,
		Email:          cleanEmail,
		Name:           userName,
		Role:           normRole,
		CreatedAt:      createdAt,
	}, nil
}

func (s *Service) CreateInvitation(ctx context.Context, orgID, inviterID, email, role string) (*Invitation, error) {
	cleanEmail, err := security.ValidateEmail(email)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	normRole := auth.NormalizeRole(role)
	if normRole == "" {
		normRole = auth.RoleViewer
	}
	tokBytes := make([]byte, 24)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tokBytes)
	id := uuid.NewString()
	now := time.Now().UTC()
	exp := now.Add(72 * time.Hour)

	var inviterPtr *string
	if _, err := uuid.Parse(inviterID); err == nil {
		inviterPtr = &inviterID
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.organization_invitations (id, organization_id, email, role, token, invited_by, expires_at, created_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::uuid, $7, $8)
	`, id, orgID, cleanEmail, normRole, token, inviterPtr, exp, now)
	if err != nil {
		return nil, err
	}
	return &Invitation{
		ID:             id,
		OrganizationID: orgID,
		Email:          cleanEmail,
		Role:           normRole,
		Token:          token,
		ExpiresAt:      exp,
		CreatedAt:      now,
	}, nil
}

func (s *Service) AcceptInvitation(ctx context.Context, token, userID string) (*OrgMember, error) {
	var invID, orgID, role string
	var expiresAt time.Time
	var acceptedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, organization_id::text, role, expires_at, accepted_at
		FROM recoverx.organization_invitations
		WHERE token = $1
	`, token).Scan(&invID, &orgID, &role, &expiresAt, &acceptedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if acceptedAt != nil || time.Now().UTC().After(expiresAt) {
		return nil, ErrInviteExpired
	}

	var email, name string
	if err := s.pool.QueryRow(ctx, `SELECT email, name FROM recoverx.users WHERE id = $1::uuid`, userID).Scan(&email, &name); err != nil {
		return nil, ErrNotFound
	}

	var memberID string
	var createdAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO recoverx.organization_members (organization_id, user_id, role)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (organization_id, user_id) DO UPDATE SET role = EXCLUDED.role
		RETURNING id::text, created_at
	`, orgID, userID, role).Scan(&memberID, &createdAt)
	if err != nil {
		return nil, err
	}

	_, _ = s.pool.Exec(ctx, `UPDATE recoverx.organization_invitations SET accepted_at = CURRENT_TIMESTAMP WHERE id = $1::uuid`, invID)
	return &OrgMember{
		ID:             memberID,
		OrganizationID: orgID,
		UserID:         userID,
		Email:          email,
		Name:           name,
		Role:           role,
		CreatedAt:      createdAt,
	}, nil
}

// ─── Projects ─────────────────────────────────────────────────────────────────

func (s *Service) CreateProject(ctx context.Context, orgID, name, slug, description string) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: project name is required", ErrInvalidInput)
	}
	cleanSlug, err := security.ValidateSlug(slug)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.projects (id, organization_id, name, slug, description, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $6)
	`, id, orgID, name, cleanSlug, description, now)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			return nil, fmt.Errorf("%w: project slug already exists in organization", ErrConflict)
		}
		return nil, err
	}
	return &Project{
		ID:             id,
		OrganizationID: orgID,
		Name:           name,
		Slug:           cleanSlug,
		Description:    description,
		CreatedAt:      now,
	}, nil
}

func (s *Service) ListProjects(ctx context.Context, orgID string) ([]*Project, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, organization_id::text, name, slug, description, created_at
		FROM recoverx.projects
		WHERE organization_id = $1::uuid
		ORDER BY created_at ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.Description, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, nil
}

// ─── Clusters & Settings ──────────────────────────────────────────────────────

func (s *Service) RegisterCluster(ctx context.Context, orgID, projectID, clusterKey, name, stanza, env string) (*ManagedCluster, error) {
	cleanKey, err := security.ValidateIdentifier(clusterKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = cleanKey
	}
	if stanza == "" {
		stanza = "recoverx"
	}
	if env == "" {
		env = "production"
	}

	// Verify project belongs to orgID (enforces org isolation)
	var projOrg string
	err = s.pool.QueryRow(ctx, `SELECT organization_id::text FROM recoverx.projects WHERE id = $1::uuid`, projectID).Scan(&projOrg)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: project not found", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if projOrg != orgID {
		return nil, fmt.Errorf("%w: project belongs to a different organization", ErrForbidden)
	}

	id := uuid.NewString()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.managed_clusters (id, organization_id, project_id, cluster_key, name, stanza, environment)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7)
	`, id, orgID, projectID, cleanKey, name, stanza, env)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			return nil, fmt.Errorf("%w: cluster_key already exists", ErrConflict)
		}
		return nil, err
	}
	return s.GetCluster(ctx, orgID, cleanKey)
}

func (s *Service) ListClusters(ctx context.Context, orgID string) ([]*ManagedCluster, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, organization_id::text, project_id::text, cluster_key, name, stanza, environment, status,
		       monitoring_config, failure_detection_config, backup_config, wal_archiving_config,
		       replication_config, recovery_policy, failover_policy, notification_config,
		       created_at, updated_at
		FROM recoverx.managed_clusters
		WHERE ($1 = '' OR organization_id::text = $1)
		ORDER BY created_at ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*ManagedCluster
	for rows.Next() {
		c, err := scanCluster(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) GetCluster(ctx context.Context, orgID, clusterIDOrKey string) (*ManagedCluster, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id::text, organization_id::text, project_id::text, cluster_key, name, stanza, environment, status,
		       monitoring_config, failure_detection_config, backup_config, wal_archiving_config,
		       replication_config, recovery_policy, failover_policy, notification_config,
		       created_at, updated_at
		FROM recoverx.managed_clusters
		WHERE (cluster_key = $1 OR id::text = $1)
		  AND ($2 = '' OR organization_id::text = $2)
		LIMIT 1
	`, clusterIDOrKey, orgID)
	c, err := scanCluster(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// UpdateClusterConfig updates a specific configuration section (monitoring, detection, backup,
// wal, replication, recovery, failover, or notifications) for a cluster.
func (s *Service) UpdateClusterConfig(ctx context.Context, orgID, clusterIDOrKey, section string, cfg map[string]any) (*ManagedCluster, error) {
	colMap := map[string]string{
		"monitoring":    "monitoring_config",
		"detection":     "failure_detection_config",
		"backup":        "backup_config",
		"wal":           "wal_archiving_config",
		"replication":   "replication_config",
		"recovery":      "recovery_policy",
		"failover":      "failover_policy",
		"notifications": "notification_config",
	}
	col, ok := colMap[section]
	if !ok {
		return nil, fmt.Errorf("%w: unknown config section %q", ErrInvalidInput, section)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid config JSON", ErrInvalidInput)
	}

	query := fmt.Sprintf(`
		UPDATE recoverx.managed_clusters
		SET %s = $1::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE (cluster_key = $2 OR id::text = $2)
		  AND ($3 = '' OR organization_id::text = $3)
	`, col)
	tag, err := s.pool.Exec(ctx, query, string(raw), clusterIDOrKey, orgID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.GetCluster(ctx, orgID, clusterIDOrKey)
}

func scanCluster(row pgx.Row) (*ManagedCluster, error) {
	var c ManagedCluster
	var mon, det, bak, wal, rep, rec, fail, notif []byte
	err := row.Scan(
		&c.ID, &c.OrganizationID, &c.ProjectID, &c.ClusterKey, &c.Name, &c.Stanza, &c.Environment, &c.Status,
		&mon, &det, &bak, &wal, &rep, &rec, &fail, &notif,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(mon, &c.MonitoringConfig)
	_ = json.Unmarshal(det, &c.FailureDetectionConfig)
	_ = json.Unmarshal(bak, &c.BackupConfig)
	_ = json.Unmarshal(wal, &c.WALArchivingConfig)
	_ = json.Unmarshal(rep, &c.ReplicationConfig)
	_ = json.Unmarshal(rec, &c.RecoveryPolicy)
	_ = json.Unmarshal(fail, &c.FailoverPolicy)
	_ = json.Unmarshal(notif, &c.NotificationConfig)
	return &c, nil
}

// ─── Nodes & Encrypted Credentials ────────────────────────────────────────────

type RegisterNodeInput struct {
	NodeKey    string         `json:"node_key"`
	Name       string         `json:"name"`
	Role       string         `json:"role"`
	Host       string         `json:"host"`
	Port       int            `json:"port"`
	DBUser     string         `json:"db_user"`
	Password   string         `json:"password,omitempty"` // Encrypted via AES-256-GCM; never stored plaintext or returned
	NodeConfig map[string]any `json:"node_config,omitempty"`
}

func (s *Service) RegisterNode(ctx context.Context, orgID, clusterIDOrKey string, in RegisterNodeInput) (*ManagedNode, error) {
	cluster, err := s.GetCluster(ctx, orgID, clusterIDOrKey)
	if err != nil {
		return nil, err
	}
	cleanKey, err := security.ValidateIdentifier(in.NodeKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	cleanHost, err := security.ValidateHost(in.Host)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if in.Port == 0 {
		in.Port = 5432
	}
	if err := security.ValidatePort(in.Port); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role != "primary" && role != "replica" {
		role = "replica"
	}
	if in.Name == "" {
		in.Name = cleanKey
	}
	if in.DBUser == "" {
		in.DBUser = "recoverx"
	}

	var encCreds string
	if in.Password != "" {
		if s.secrets == nil {
			return nil, errors.New("secrets provider not configured")
		}
		encCreds, err = s.secrets.Encrypt(in.Password)
		if err != nil {
			return nil, fmt.Errorf("encrypt credentials: %w", err)
		}
	}

	if in.NodeConfig == nil {
		in.NodeConfig = map[string]any{"max_connections": 200, "sslmode": "disable"}
	}
	cfgRaw, _ := json.Marshal(in.NodeConfig)

	var nodeID string
	var createdAt, updatedAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO recoverx.managed_nodes (
			cluster_id, organization_id, node_key, name, role, host, port, status, db_user, encrypted_credentials, node_config
		) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, 'healthy', $8, $9, $10::jsonb)
		ON CONFLICT (cluster_id, node_key) DO UPDATE SET
			name = EXCLUDED.name,
			role = EXCLUDED.role,
			host = EXCLUDED.host,
			port = EXCLUDED.port,
			db_user = EXCLUDED.db_user,
			encrypted_credentials = CASE WHEN EXCLUDED.encrypted_credentials <> '' THEN EXCLUDED.encrypted_credentials ELSE recoverx.managed_nodes.encrypted_credentials END,
			node_config = EXCLUDED.node_config,
			updated_at = CURRENT_TIMESTAMP
		RETURNING id::text, created_at, updated_at
	`, cluster.ID, cluster.OrganizationID, cleanKey, in.Name, role, cleanHost, in.Port, in.DBUser, encCreds, string(cfgRaw)).Scan(&nodeID, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}

	// Sync to core cluster_nodes table so real monitoring/detection/failover engines pick it up
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO recoverx.cluster_nodes (name, role, host, port, status)
		VALUES ($1, $2, $3, $4, 'healthy')
		ON CONFLICT (name) DO UPDATE SET
			role = EXCLUDED.role,
			host = EXCLUDED.host,
			port = EXCLUDED.port,
			updated_at = CURRENT_TIMESTAMP
	`, in.Name, role, cleanHost, in.Port)

	return &ManagedNode{
		ID:             nodeID,
		ClusterID:      cluster.ID,
		OrganizationID: cluster.OrganizationID,
		NodeKey:        cleanKey,
		Name:           in.Name,
		Role:           role,
		Host:           cleanHost,
		Port:           in.Port,
		Status:         "healthy",
		DBUser:         in.DBUser,
		HasCredentials: encCreds != "",
		NodeConfig:     in.NodeConfig,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func (s *Service) ListNodes(ctx context.Context, orgID, clusterIDOrKey string) ([]*ManagedNode, error) {
	cluster, err := s.GetCluster(ctx, orgID, clusterIDOrKey)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, cluster_id::text, organization_id::text, node_key, name, role, host, port,
		       status, db_user, (encrypted_credentials <> '') AS has_credentials, node_config, created_at, updated_at
		FROM recoverx.managed_nodes
		WHERE cluster_id = $1::uuid
		ORDER BY created_at ASC
	`, cluster.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*ManagedNode
	for rows.Next() {
		var n ManagedNode
		var cfgRaw []byte
		if err := rows.Scan(
			&n.ID, &n.ClusterID, &n.OrganizationID, &n.NodeKey, &n.Name, &n.Role, &n.Host, &n.Port,
			&n.Status, &n.DBUser, &n.HasCredentials, &cfgRaw, &n.CreatedAt, &n.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(cfgRaw, &n.NodeConfig)
		out = append(out, &n)
	}
	return out, nil
}

func (s *Service) UpdateNodeConfig(ctx context.Context, orgID, nodeIDOrKey string, cfg map[string]any) (*ManagedNode, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid node_config", ErrInvalidInput)
	}
	var n ManagedNode
	var cfgRaw []byte
	err = s.pool.QueryRow(ctx, `
		UPDATE recoverx.managed_nodes
		SET node_config = $1::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE (node_key = $2 OR id::text = $2)
		  AND ($3 = '' OR organization_id::text = $3)
		RETURNING id::text, cluster_id::text, organization_id::text, node_key, name, role, host, port,
		          status, db_user, (encrypted_credentials <> '') AS has_credentials, node_config, created_at, updated_at
	`, string(raw), nodeIDOrKey, orgID).Scan(
		&n.ID, &n.ClusterID, &n.OrganizationID, &n.NodeKey, &n.Name, &n.Role, &n.Host, &n.Port,
		&n.Status, &n.DBUser, &n.HasCredentials, &cfgRaw, &n.CreatedAt, &n.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(cfgRaw, &n.NodeConfig)
	return &n, nil
}
