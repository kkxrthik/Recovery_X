package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/recoverx/recoverx/internal/security"
)

const (
	RoleAdmin    = "ADMIN"
	RoleOperator = "OPERATOR"
	RoleViewer   = "VIEWER"

	DefaultOrgID   = "00000000-0000-0000-0000-000000000001"
	AccessTokenTTL = 15 * time.Minute
	RefreshTTL     = 7 * 24 * time.Hour
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailExists        = errors.New("an account with this email already exists")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrSessionRevoked     = errors.New("session has been revoked")
	ErrForbidden          = errors.New("insufficient permissions")
	ErrUserNotFound       = errors.New("user not found")
)

// TokenClaims represents user identity claims encoded in a JWT.
type TokenClaims struct {
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	OrgID     string    `json:"org_id,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TokenPair contains an access token, refresh token, and metadata.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	SessionID    string `json:"session_id,omitempty"`
}

// User represents a RecoverX SaaS user (never exposes password hash).
type User struct {
	ID         string    `json:"id"`
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	GlobalRole string    `json:"role"`
	IsActive   bool      `json:"is_active"`
	OrgID      string    `json:"org_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Session represents an active refresh-token session.
type Session struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	UserAgent string     `json:"user_agent"`
	IPAddress string     `json:"ip_address"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// AuthResult is returned on Register / Login / Refresh.
type AuthResult struct {
	User   *User      `json:"user"`
	Tokens *TokenPair `json:"tokens"`
}

// Authenticator provides token generation, verification, and rotation.
type Authenticator interface {
	GenerateToken(ctx context.Context, userID, role string) (*TokenPair, error)
	ValidateToken(ctx context.Context, token string) (*TokenClaims, error)
	RefreshToken(ctx context.Context, refreshToken string) (*TokenPair, error)
}

// Service extends Authenticator with full SaaS user & session management.
type Service interface {
	Authenticator
	Register(ctx context.Context, email, name, password, role, ip, ua string) (*AuthResult, error)
	Login(ctx context.Context, email, password, ip, ua string) (*AuthResult, error)
	Logout(ctx context.Context, sessionID, userID string) error
	RefreshWithUser(ctx context.Context, refreshToken, ip, ua string) (*AuthResult, error)
	GetUser(ctx context.Context, userID string) (*User, error)
	ListSessions(ctx context.Context, userID string) ([]*Session, error)
	RevokeSession(ctx context.Context, sessionID, userID string) error
	IsSessionActive(ctx context.Context, sessionID string) (bool, error)
}

type service struct {
	pool      *pgxpool.Pool
	jwtSecret string
}

// New creates an auth Service backed by PostgreSQL and HMAC-SHA256 JWT signing.
func New(pool *pgxpool.Pool, jwtSecret string) Service {
	return &service{pool: pool, jwtSecret: jwtSecret}
}

// NormalizeRole maps role strings to canonical ADMIN / OPERATOR / VIEWER.
func NormalizeRole(role string) string {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case RoleAdmin:
		return RoleAdmin
	case RoleOperator:
		return RoleOperator
	case RoleViewer:
		return RoleViewer
	default:
		return ""
	}
}

// RoleRank returns the privilege level of a role.
func RoleRank(role string) int {
	switch NormalizeRole(role) {
	case RoleAdmin:
		return 3
	case RoleOperator:
		return 2
	case RoleViewer:
		return 1
	default:
		return 0
	}
}

// HasMinimumRole checks whether actualRole meets or exceeds requiredRole.
func HasMinimumRole(actualRole, requiredRole string) bool {
	return RoleRank(actualRole) >= RoleRank(requiredRole) && RoleRank(requiredRole) > 0
}

// HashPassword hashes a plaintext password with bcrypt (cost 12).
func HashPassword(password string) (string, error) {
	if err := security.ValidatePassword(password); err != nil {
		return "", err
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(b), nil
}

// CheckPassword verifies a plaintext password against a bcrypt hash.
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *service) signAccessToken(userID, email, role, orgID, sessionID string) (string, time.Time, error) {
	exp := time.Now().UTC().Add(AccessTokenTTL)
	claims := jwt.MapClaims{
		"sub":    userID,
		"email":  email,
		"role":   NormalizeRole(role),
		"org_id": orgID,
		"sid":    sessionID,
		"iat":    time.Now().UTC().Unix(),
		"exp":    exp.Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(s.jwtSecret))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign jwt: %w", err)
	}
	return signed, exp, nil
}

func (s *service) GenerateToken(ctx context.Context, userID, role string) (*TokenPair, error) {
	norm := NormalizeRole(role)
	if norm == "" {
		norm = RoleViewer
	}
	sid := uuid.NewString()
	access, _, err := s.signAccessToken(userID, "", norm, DefaultOrgID, sid)
	if err != nil {
		return nil, err
	}
	refresh, err := generateOpaqueToken()
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		TokenType:    "Bearer",
		ExpiresIn:    int64(AccessTokenTTL.Seconds()),
		SessionID:    sid,
	}, nil
}

func (s *service) ValidateToken(ctx context.Context, tokenStr string) (*TokenClaims, error) {
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(s.jwtSecret), nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	mc, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, ErrInvalidToken
	}
	sub, _ := mc["sub"].(string)
	email, _ := mc["email"].(string)
	role, _ := mc["role"].(string)
	orgID, _ := mc["org_id"].(string)
	sid, _ := mc["sid"].(string)
	var exp time.Time
	if expF, ok := mc["exp"].(float64); ok {
		exp = time.Unix(int64(expF), 0).UTC()
	}

	if sid != "" && s.pool != nil {
		active, err := s.IsSessionActive(ctx, sid)
		if err == nil && !active {
			return nil, ErrSessionRevoked
		}
	}

	return &TokenClaims{
		UserID:    sub,
		Email:     email,
		Role:      NormalizeRole(role),
		OrgID:     orgID,
		SessionID: sid,
		ExpiresAt: exp,
	}, nil
}

func (s *service) IsSessionActive(ctx context.Context, sessionID string) (bool, error) {
	if s.pool == nil {
		return true, nil
	}
	if _, err := uuid.Parse(sessionID); err != nil {
		return true, nil // synthetic/stateless token without DB session UUID
	}
	var revokedAt *time.Time
	var expiresAt time.Time
	err := s.pool.QueryRow(ctx, `SELECT revoked_at, expires_at FROM recoverx.sessions WHERE id = $1::uuid`, sessionID).Scan(&revokedAt, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return revokedAt == nil && time.Now().UTC().Before(expiresAt), nil
}

func (s *service) Register(ctx context.Context, email, name, password, requestedRole, ip, ua string) (*AuthResult, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	cleanEmail, err := security.ValidateEmail(email)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.Split(cleanEmail, "@")[0]
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	// Bootstrap safety: first registered user becomes ADMIN if no users exist yet;
	// otherwise default to VIEWER unless explicitly authorized (caller validates).
	var userCount int
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM recoverx.users`).Scan(&userCount)
	role := NormalizeRole(requestedRole)
	if userCount == 0 && role == "" {
		role = RoleAdmin
	} else if role == "" {
		role = RoleViewer
	}

	var exists bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM recoverx.users WHERE email = $1)`, cleanEmail).Scan(&exists)
	if exists {
		return nil, ErrEmailExists
	}

	userID := uuid.NewString()
	now := time.Now().UTC()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.users (id, email, name, password_hash, global_role, is_active, created_at, updated_at)
		VALUES ($1::uuid, $2, $3, $4, $5, true, $6, $6)
	`, userID, cleanEmail, name, hash, role, now)
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}

	// Add to default organization so the user has an initial workspace membership
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO recoverx.organization_members (organization_id, user_id, role)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (organization_id, user_id) DO NOTHING
	`, DefaultOrgID, userID, role)

	user := &User{
		ID:         userID,
		Email:      cleanEmail,
		Name:       name,
		GlobalRole: role,
		IsActive:   true,
		OrgID:      DefaultOrgID,
		CreatedAt:  now,
	}
	tokens, err := s.createSession(ctx, user, ip, ua)
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: user, Tokens: tokens}, nil
}

func (s *service) Login(ctx context.Context, email, password, ip, ua string) (*AuthResult, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	cleanEmail, err := security.ValidateEmail(email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	var u User
	var hash string
	err = s.pool.QueryRow(ctx, `
		SELECT id::text, email, name, password_hash, global_role, is_active, created_at
		FROM recoverx.users
		WHERE email = $1
	`, cleanEmail).Scan(&u.ID, &u.Email, &u.Name, &hash, &u.GlobalRole, &u.IsActive, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) || !u.IsActive || !CheckPassword(hash, password) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("query user: %w", err)
	}

	// Resolve primary organization membership if available
	var orgID string
	var memberRole string
	_ = s.pool.QueryRow(ctx, `
		SELECT organization_id::text, role
		FROM recoverx.organization_members
		WHERE user_id = $1::uuid
		ORDER BY created_at ASC
		LIMIT 1
	`, u.ID).Scan(&orgID, &memberRole)
	if orgID == "" {
		orgID = DefaultOrgID
	}
	u.OrgID = orgID

	tokens, err := s.createSession(ctx, &u, ip, ua)
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: &u, Tokens: tokens}, nil
}

func (s *service) createSession(ctx context.Context, u *User, ip, ua string) (*TokenPair, error) {
	sid := uuid.NewString()
	refreshRaw, err := generateOpaqueToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	exp := now.Add(RefreshTTL)
	_, err = s.pool.Exec(ctx, `
		INSERT INTO recoverx.sessions (id, user_id, refresh_token_hash, user_agent, ip_address, expires_at, created_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7)
	`, sid, u.ID, hashToken(refreshRaw), ua, ip, exp, now)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	access, _, err := s.signAccessToken(u.ID, u.Email, u.GlobalRole, u.OrgID, sid)
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refreshRaw,
		TokenType:    "Bearer",
		ExpiresIn:    int64(AccessTokenTTL.Seconds()),
		SessionID:    sid,
	}, nil
}

func (s *service) RefreshToken(ctx context.Context, refreshToken string) (*TokenPair, error) {
	res, err := s.RefreshWithUser(ctx, refreshToken, "", "")
	if err != nil {
		return nil, err
	}
	return res.Tokens, nil
}

func (s *service) RefreshWithUser(ctx context.Context, refreshToken, ip, ua string) (*AuthResult, error) {
	if s.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	if strings.TrimSpace(refreshToken) == "" {
		return nil, ErrInvalidToken
	}

	var sid, userID string
	var expiresAt time.Time
	var revokedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, user_id::text, expires_at, revoked_at
		FROM recoverx.sessions
		WHERE refresh_token_hash = $1
	`, hashToken(refreshToken)).Scan(&sid, &userID, &expiresAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, fmt.Errorf("lookup session: %w", err)
	}
	if revokedAt != nil || time.Now().UTC().After(expiresAt) {
		return nil, ErrSessionRevoked
	}

	// Rotate: revoke old session and issue a fresh session + token pair
	_, _ = s.pool.Exec(ctx, `UPDATE recoverx.sessions SET revoked_at = CURRENT_TIMESTAMP WHERE id = $1::uuid`, sid)

	user, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	tokens, err := s.createSession(ctx, user, ip, ua)
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: user, Tokens: tokens}, nil
}

func (s *service) Logout(ctx context.Context, sessionID, userID string) error {
	if s.pool == nil || sessionID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE recoverx.sessions
		SET revoked_at = CURRENT_TIMESTAMP
		WHERE id = $1::uuid AND user_id = $2::uuid AND revoked_at IS NULL
	`, sessionID, userID)
	return err
}

func (s *service) GetUser(ctx context.Context, userID string) (*User, error) {
	if s.pool == nil {
		return nil, ErrUserNotFound
	}
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, email, name, global_role, is_active, created_at
		FROM recoverx.users
		WHERE id = $1::uuid
	`, userID).Scan(&u.ID, &u.Email, &u.Name, &u.GlobalRole, &u.IsActive, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = s.pool.QueryRow(ctx, `
		SELECT organization_id::text FROM recoverx.organization_members
		WHERE user_id = $1::uuid ORDER BY created_at ASC LIMIT 1
	`, u.ID).Scan(&u.OrgID)
	if u.OrgID == "" {
		u.OrgID = DefaultOrgID
	}
	return &u, nil
}

func (s *service) ListSessions(ctx context.Context, userID string) ([]*Session, error) {
	if s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, user_id::text, user_agent, ip_address, expires_at, revoked_at, created_at
		FROM recoverx.sessions
		WHERE user_id = $1::uuid
		ORDER BY created_at DESC
		LIMIT 25
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.UserAgent, &sess.IPAddress, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, &sess)
	}
	return list, nil
}

func (s *service) RevokeSession(ctx context.Context, sessionID, userID string) error {
	return s.Logout(ctx, sessionID, userID)
}
