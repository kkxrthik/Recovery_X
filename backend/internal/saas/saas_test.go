package saas_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	apiauth "github.com/recoverx/recoverx/internal/api/auth"
	apibackup "github.com/recoverx/recoverx/internal/api/backup"
	apifailover "github.com/recoverx/recoverx/internal/api/failover"
	apirecovery "github.com/recoverx/recoverx/internal/api/recovery"
	"github.com/recoverx/recoverx/internal/audit"
	"github.com/recoverx/recoverx/internal/auth"
	"github.com/recoverx/recoverx/internal/middleware"
	"github.com/recoverx/recoverx/internal/saas"
)

func TestRBACAndOrgIsolationMiddleware(t *testing.T) {
	secret := "test-jwt-secret"
	authSvc := auth.New(nil, secret)

	viewerTok, _ := authSvc.GenerateToken(context.Background(), "u-viewer", auth.RoleViewer)
	opTok, _ := authSvc.GenerateToken(context.Background(), "u-op", auth.RoleOperator)
	adminTok, _ := authSvc.GenerateToken(context.Background(), "u-admin", auth.RoleAdmin)

	r := chi.NewRouter()
	reqAuth := middleware.RequireAuth(secret)
	orgIsolation := middleware.RequireOrgAccess(
		func(ctx context.Context, userID, orgID string) (string, bool, error) {
			if orgID == auth.DefaultOrgID {
				return auth.RoleAdmin, true, nil
			}
			return "", false, nil // deny Org B
		},
		nil,
	)

	r.With(reqAuth, middleware.RequireRole(auth.RoleOperator), orgIsolation).Post("/api/clusters/{id}/failover", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	r.With(reqAuth, middleware.RequireRole(auth.RoleAdmin), orgIsolation).Put("/api/organizations/{orgId}/settings", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// 1. Unauthenticated -> 401
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/clusters/c1/failover", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. VIEWER attempting failover -> 403
	req := httptest.NewRequest(http.MethodPost, "/api/clusters/c1/failover", nil)
	req.Header.Set("Authorization", "Bearer "+viewerTok.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("VIEWER expected 403 on failover, got %d", rec.Code)
	}

	// 3. OPERATOR allowed failover -> 202
	req = httptest.NewRequest(http.MethodPost, "/api/clusters/c1/failover", nil)
	req.Header.Set("Authorization", "Bearer "+opTok.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("OPERATOR expected 202 on failover, got %d", rec.Code)
	}

	// 4. OPERATOR attempting ADMIN settings -> 403
	req = httptest.NewRequest(http.MethodPut, "/api/organizations/"+auth.DefaultOrgID+"/settings", nil)
	req.Header.Set("Authorization", "Bearer "+opTok.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("OPERATOR expected 403 on admin settings, got %d", rec.Code)
	}

	// 5. ADMIN accessing another org -> 403 (Organization Isolation)
	req = httptest.NewRequest(http.MethodPut, "/api/organizations/00000000-0000-0000-0000-000000000999/settings", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-org access expected 403, got %d", rec.Code)
	}

	// 6. ADMIN accessing own org -> 200
	req = httptest.NewRequest(http.MethodPut, "/api/organizations/"+auth.DefaultOrgID+"/settings", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ADMIN own org expected 200, got %d", rec.Code)
	}
}

func TestManagedNodeNeverExposesPasswordInJSON(t *testing.T) {
	node := saas.ManagedNode{
		ID:             "n1",
		NodeKey:        "primary-1",
		Host:           "postgres-primary",
		Port:           5432,
		DBUser:         "recoverx",
		HasCredentials: true,
	}
	raw, err := json.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if strings.Contains(s, "password") || strings.Contains(s, "encrypted_credentials") {
		t.Fatalf("ManagedNode JSON leaked credential fields: %s", s)
	}
}

func TestAuditLoggerAndCSVExport(t *testing.T) {
	logger := audit.New()
	err := logger.Log(context.Background(), &audit.AuditRecord{
		OrganizationID: auth.DefaultOrgID,
		Actor:          "alice@recoverx.io",
		Role:           auth.RoleAdmin,
		Action:         "cluster.failover",
		Target:         "recoverx-default",
		Status:         "success",
		Details:        "manual switchover",
	})
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	recs, err := logger.Query(context.Background(), audit.QueryFilter{OrganizationID: auth.DefaultOrgID})
	if err != nil || len(recs) != 1 {
		t.Fatalf("expected 1 audit record, got %d (err=%v)", len(recs), err)
	}
	var buf bytes.Buffer
	if err := logger.Export(context.Background(), audit.QueryFilter{OrganizationID: auth.DefaultOrgID}, &buf); err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if !strings.Contains(buf.String(), "cluster.failover") {
		t.Fatalf("CSV export missing expected action: %s", buf.String())
	}
}

func TestInvalidAPIRequestsRejectedCleanly(t *testing.T) {
	authH := apiauth.NewHandler(auth.New(nil, "sec"), audit.New())
	rec := httptest.NewRecorder()
	authH.Login(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader("{bad-json")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad login JSON, got %d", rec.Code)
	}

	bakH := apibackup.NewHandler(nil)
	rec = httptest.NewRecorder()
	bakH.Create(rec, httptest.NewRequest(http.MethodPost, "/api/backups", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when backup manager nil, got %d", rec.Code)
	}

	failH := apifailover.NewHandler(nil)
	rec = httptest.NewRecorder()
	failH.TriggerManualFailover(rec, httptest.NewRequest(http.MethodPost, "/api/clusters/c1/failover", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when failover engine nil, got %d", rec.Code)
	}

	recH := apirecovery.NewHandler(nil, nil, nil, nil)
	rec = httptest.NewRecorder()
	recH.TriggerPITR(rec, httptest.NewRequest(http.MethodPost, "/api/clusters/c1/pitr", strings.NewReader("{}")))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when recovery engine nil, got %d", rec.Code)
	}
}
