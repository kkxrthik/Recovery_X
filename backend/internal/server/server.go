package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	apibackup "github.com/recoverx/recoverx/internal/api/backup"
	apiauth "github.com/recoverx/recoverx/internal/api/auth"
	apicluster "github.com/recoverx/recoverx/internal/api/cluster"
	apicoord "github.com/recoverx/recoverx/internal/api/coordination"
	apidetect "github.com/recoverx/recoverx/internal/api/detection"
	apidocs "github.com/recoverx/recoverx/internal/api/docs"
	apifailover "github.com/recoverx/recoverx/internal/api/failover"
	apifence "github.com/recoverx/recoverx/internal/api/fencing"
	"github.com/recoverx/recoverx/internal/api/health"
	apimon "github.com/recoverx/recoverx/internal/api/monitoring"
	apiplatform "github.com/recoverx/recoverx/internal/api/platform"
	apirecovery "github.com/recoverx/recoverx/internal/api/recovery"
	apirepl "github.com/recoverx/recoverx/internal/api/replication"
	apisaas "github.com/recoverx/recoverx/internal/api/saas"
	"github.com/recoverx/recoverx/internal/audit"
	"github.com/recoverx/recoverx/internal/auth"
	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/cluster"
	"github.com/recoverx/recoverx/internal/config"
	"github.com/recoverx/recoverx/internal/consistency"
	"github.com/recoverx/recoverx/internal/coordination"
	"github.com/recoverx/recoverx/internal/detection"
	"github.com/recoverx/recoverx/internal/failover"
	"github.com/recoverx/recoverx/internal/fencing"
	"github.com/recoverx/recoverx/internal/middleware"
	"github.com/recoverx/recoverx/internal/monitoring"
	"github.com/recoverx/recoverx/internal/notifications"
	"github.com/recoverx/recoverx/internal/pitr"
	"github.com/recoverx/recoverx/internal/postgres"
	"github.com/recoverx/recoverx/internal/recovery"
	"github.com/recoverx/recoverx/internal/reliability"
	"github.com/recoverx/recoverx/internal/replication"
	"github.com/recoverx/recoverx/internal/saas"
	"github.com/recoverx/recoverx/internal/security"
	"github.com/recoverx/recoverx/internal/wal"
)

// Server encapsulates the HTTP server, router, and dependencies.
type Server struct {
	cfg          *config.Config
	logger       *slog.Logger
	pg           *postgres.Pool
	router       *chi.Mux
	monEngine    monitoring.Engine
	detectEngine detection.Engine
	coord        coordination.Coordinator
	fencer       fencing.FencingManager
	failoverEng  failover.Engine
	recoveryEng  recovery.Engine
}

// New creates and configures a new Server instance.
func New(cfg *config.Config, logger *slog.Logger, pg *postgres.Pool) *Server {
	r := chi.NewRouter()

	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.RealIP)
	r.Use(security.CORSMiddleware(cfg.Environment))
	r.Use(middleware.RequestLogger(logger))
	r.Use(middleware.RecoverPanic(logger))

	// Prompt 8 Security, Auth, Audit & SaaS Core Services
	secretsProvider, _ := security.NewSecretsProvider(cfg.JWTSecret)
	auditLogger := audit.New(pg.DB())
	authSvc := auth.New(pg.DB(), cfg.JWTSecret)
	saasSvc := saas.NewService(pg.DB(), secretsProvider)
	bench := reliability.New(pg.DB())
	notifier := notifications.New()

	authLimiter := security.NewRateLimiter(30, 10)
	opsLimiter := security.NewRateLimiter(20, 5)
	requireAuth := middleware.RequireAuthWithChecker(cfg.JWTSecret, authSvc.IsSessionActive)
	requireOrg := middleware.RequireOrgAccess(saasSvc.CheckOrgMembership, saasSvc.ResolveClusterOrg)
	requireOperator := middleware.RequireRole(auth.RoleOperator)
	requireAdmin := middleware.RequireRole(auth.RoleAdmin)

	// Core Health & Observability
	healthHandler := health.NewHandler(pg)
	r.Get("/api/v1/health", healthHandler.Health)
	r.Get("/api/health", healthHandler.Health)
	// Also handle HEAD requests (used by Docker/wget --spider health checks)
	r.MethodFunc(http.MethodHead, "/api/v1/health", healthHandler.Health)
	r.MethodFunc(http.MethodHead, "/api/health", healthHandler.Health)
	r.Handle("/metrics", promhttp.Handler())

	// Cluster Management & Replication
	var clusterMgr cluster.ClusterManager
	var replMonitor replication.ReplicationMonitor
	var backupMgr backup.BackupManager
	var walIntel wal.WALIntelligence

	if pg != nil && pg.DB() != nil {
		clusterMgr = cluster.New(pg.DB(), "postgres-primary", 5432)
		replMonitor = replication.New(pg.DB())
		backupMgr = backup.New(pg.DB(), "recoverx", nil)
		walIntel = wal.New(pg.DB(), nil)
	}

	// Monitoring & WAL Intelligence Engine (Prompt 3)
	monEngine := monitoring.NewEngine(
		pg.DB(),
		logger,
		clusterMgr,
		backupMgr,
		walIntel,
		nil,
	)

	clusterHandler := apicluster.NewHandler(clusterMgr)
	r.Get("/api/v1/cluster/topology", clusterHandler.Topology)
	r.Get("/api/v1/cluster/nodes", clusterHandler.Nodes)

	// Replication Monitoring
	replHandler := apirepl.NewHandler(replMonitor)
	r.Get("/api/v1/replication/overview", replHandler.Overview)
	r.Get("/api/v1/replication/lag", replHandler.Lag)
	r.Get("/api/v1/replication/slots", replHandler.Slots)
	r.Get("/api/v1/replication/desync", replHandler.Desync)

	// Backup Management
	backupHandler := apibackup.NewHandler(backupMgr)
	r.Get("/api/v1/backup/list", backupHandler.List)
	r.Post("/api/v1/backup/create", backupHandler.Create)
	r.Get("/api/v1/backup/integrity", backupHandler.Integrity)
	r.Get("/api/v1/backup/archive-status", backupHandler.ArchiveStatus)

	// Prompt 3 Endpoints: Mount on /api and /api/v1
	monHandler := apimon.NewHandler(monEngine)

	registerMonitoringRoutes := func(prefix string) {
		r.Get(prefix+"/clusters", monHandler.GetClusters)
		r.Get(prefix+"/clusters/{id}/health", monHandler.GetClusterHealth)
		r.Get(prefix+"/nodes", monHandler.GetNodes)
		r.Get(prefix+"/nodes/{id}/health", monHandler.GetNodeHealth)
		r.Get(prefix+"/nodes/{id}/replication", monHandler.GetNodeReplication)
		r.Get(prefix+"/nodes/{id}/wal", monHandler.GetNodeWAL)
		r.Get(prefix+"/backups", monHandler.GetBackups)
		r.Get(prefix+"/backups/{id}", monHandler.GetBackupByID)
		r.Post(prefix+"/backups", backupHandler.Create)
	}

	registerMonitoringRoutes("/api")
	registerMonitoringRoutes("/api/v1")

	// Prompt 4 Failure Detection Engine
	detectEngine := detection.NewEngine(
		pg.DB(),
		logger,
		clusterMgr,
		monEngine,
		nil,
		cfg.EtcdEndpoints,
	)
	detectHandler := apidetect.NewHandler(detectEngine)

	registerDetectionRoutes := func(prefix string) {
		r.Get(prefix+"/events", detectHandler.GetEvents)
		r.Get(prefix+"/events/{id}", detectHandler.GetEventByID)
		r.Get(prefix+"/nodes/{id}/state", detectHandler.GetNodeState)
		r.Get(prefix+"/clusters/{id}/failures", detectHandler.GetClusterFailures)
		r.Get(prefix+"/clusters/{id}/failover-eligibility", detectHandler.GetFailoverEligibility)
		r.Post(prefix+"/nodes/{id}/maintenance", detectHandler.SetMaintenance)
	}

	registerDetectionRoutes("/api")
	registerDetectionRoutes("/api/v1")

	// Prompt 5 Distributed Coordination & Fencing
	coord := coordination.New(
		pg.DB(),
		logger,
		&coordination.Config{
			ClusterID:         "recoverx-default",
			Endpoints:         cfg.EtcdEndpoints,
			DialTimeout:       3 * time.Second,
			LeaseTTLSeconds:   10,
			HeartbeatInterval: 3 * time.Second,
			CandidateID:       "recoverx-controller-1",
		},
	)
	coordHandler := apicoord.NewHandler(coord)

	fencer := fencing.New(pg.DB(), logger, "recoverx-default")
	fenceHandler := apifence.NewHandler(fencer)

	registerCoordinationRoutes := func(prefix string) {
		r.Get(prefix+"/coordination/leader", coordHandler.GetLeader)
		r.Get(prefix+"/coordination/status", coordHandler.GetStatus)
		r.Get(prefix+"/coordination/events", coordHandler.GetEvents)
	}

	registerFencingRoutes := func(prefix string) {
		r.Get(prefix+"/fencing/status", fenceHandler.GetStatus)
		r.Get(prefix+"/fencing/status/{id}", fenceHandler.GetNodeStatus)
		r.Post(prefix+"/fencing/fence", fenceHandler.Fence)
		r.Post(prefix+"/fencing/unfence", fenceHandler.Unfence)
	}

	registerCoordinationRoutes("/api")
	registerCoordinationRoutes("/api/v1")
	registerFencingRoutes("/api")
	registerFencingRoutes("/api/v1")

	// Prompt 6 Failover Engine
	failoverEng := failover.NewEngine(
		pg.DB(),
		logger,
		"recoverx-default",
		coord,
		fencer,
		detectEngine,
		monEngine,
		cfg.EtcdEndpoints,
	)
	failoverHandler := apifailover.NewHandler(failoverEng)

	registerFailoverRoutes := func(prefix string) {
		r.Get(prefix+"/failovers", failoverHandler.ListFailovers)
		r.Get(prefix+"/failovers/{id}", failoverHandler.GetFailover)
		r.With(opsLimiter.Middleware("failover"), requireAuth, requireOperator, requireOrg).Post(prefix+"/clusters/{id}/failover", failoverHandler.TriggerManualFailover)
		r.Get(prefix+"/clusters/{id}/primary", failoverHandler.GetClusterPrimary)
		r.Get(prefix+"/clusters/{id}/topology", failoverHandler.GetTopology)
	}

	registerFailoverRoutes("/api")
	registerFailoverRoutes("/api/v1")

	// Prompt 7 Recovery Orchestration, Consistency Verification & PITR
	verifier := consistency.NewVerifier(pg.DB(), logger)
	pitrMgr := pitr.NewManager(logger, backupMgr, verifier, nil)
	recoveryEng := recovery.NewEngine(
		pg.DB(),
		logger,
		"recoverx-default",
		cfg.EtcdEndpoints,
		coord,
		fencer,
		failoverEng,
		backupMgr,
		pitrMgr,
		verifier,
	)
	recoveryHandler := apirecovery.NewHandler(recoveryEng, pitrMgr, verifier, failoverEng)

	registerRecoveryRoutes := func(prefix string) {
		r.Get(prefix+"/recovery", recoveryHandler.ListRecoveries)
		r.Get(prefix+"/recovery/{id}", recoveryHandler.GetRecovery)
		r.With(opsLimiter.Middleware("recovery"), requireAuth, requireOperator, requireOrg).Post(prefix+"/clusters/{id}/recovery", recoveryHandler.TriggerRecovery)
		r.With(opsLimiter.Middleware("pitr"), requireAuth, requireOperator, requireOrg).Post(prefix+"/clusters/{id}/pitr", recoveryHandler.TriggerPITR)
		r.Get(prefix+"/clusters/{id}/recovery-points", recoveryHandler.GetRecoveryPoints)
		r.Get(prefix+"/clusters/{id}/consistency", recoveryHandler.GetConsistency)
	}

	registerRecoveryRoutes("/api")
	registerRecoveryRoutes("/api/v1")

	// Prompt 8 Complete SaaS Backend Routes (Auth, Orgs, Projects, Infra Configs, Analytics, Chaos, Audit, OpenAPI)
	authHandler := apiauth.NewHandler(authSvc, auditLogger)
	saasHandler := apisaas.NewHandler(saasSvc, auditLogger)
	platformHandler := apiplatform.NewHandler(pg.DB(), bench, auditLogger, notifier)
	docsHandler := apidocs.NewHandler()

	registerSaaSRoutes := func(prefix string) {
		// OpenAPI / Swagger Documentation
		r.Get(prefix+"/docs", docsHandler.SwaggerUI)
		r.Get(prefix+"/docs/openapi.json", docsHandler.OpenAPIJSON)

		// Authentication & Sessions
		r.With(authLimiter.Middleware("register")).Post(prefix+"/auth/register", authHandler.Register)
		r.With(authLimiter.Middleware("login")).Post(prefix+"/auth/login", authHandler.Login)
		r.With(authLimiter.Middleware("refresh")).Post(prefix+"/auth/refresh", authHandler.Refresh)
		r.With(requireAuth).Post(prefix+"/auth/logout", authHandler.Logout)
		r.With(requireAuth).Get(prefix+"/auth/me", authHandler.Me)
		r.With(requireAuth).Get(prefix+"/auth/sessions", authHandler.ListSessions)
		r.With(requireAuth).Delete(prefix+"/auth/sessions/{sessionId}", authHandler.RevokeSession)

		// Organizations, Memberships, Invitations & Projects
		r.With(requireAuth).Get(prefix+"/organizations", saasHandler.ListOrganizations)
		r.With(requireAuth).Post(prefix+"/organizations", saasHandler.CreateOrganization)
		r.With(requireAuth).Post(prefix+"/invitations/accept", saasHandler.AcceptInvitation)

		r.With(requireAuth, requireOrg).Get(prefix+"/organizations/{orgId}/members", saasHandler.ListMembers)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/organizations/{orgId}/members", saasHandler.AddOrUpdateMember)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/organizations/{orgId}/invitations", saasHandler.CreateInvitation)
		r.With(requireAuth, requireOrg).Get(prefix+"/organizations/{orgId}/projects", saasHandler.ListProjects)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/organizations/{orgId}/projects", saasHandler.CreateProject)
		r.With(requireAuth, requireOrg).Get(prefix+"/organizations/{orgId}/clusters", saasHandler.ListManagedClusters)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/organizations/{orgId}/clusters", saasHandler.RegisterCluster)

		// Managed Clusters, Nodes & Infrastructure Configuration
		r.With(requireAuth).Get(prefix+"/saas/clusters", saasHandler.ListManagedClusters)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/saas/clusters", saasHandler.RegisterCluster)
		r.With(requireAuth, requireOrg).Get(prefix+"/saas/clusters/{id}", saasHandler.GetManagedCluster)
		r.With(requireAuth, requireAdmin, requireOrg).Put(prefix+"/clusters/{id}/settings/{section}", saasHandler.UpdateClusterConfig)
		r.With(requireAuth, requireOrg).Get(prefix+"/clusters/{id}/nodes", saasHandler.ListManagedNodes)
		r.With(requireAuth, requireAdmin, requireOrg).Post(prefix+"/clusters/{id}/nodes", saasHandler.RegisterNode)
		r.With(requireAuth, requireAdmin, requireOrg).Put(prefix+"/nodes/{nodeId}/config", saasHandler.UpdateNodeConfig)

		// Protected Backup creation (OPERATOR+)
		r.With(requireAuth, requireOperator).Post(prefix+"/backups/trigger", backupHandler.Create)

		// Analytics, Chaos, Notifications & Audit History
		r.Get(prefix+"/analytics/rto-rpo", platformHandler.GetRTORPOAnalytics)
		r.Get(prefix+"/clusters/{id}/analytics/rto-rpo", platformHandler.GetRTORPOAnalytics)
		r.Get(prefix+"/chaos/results", platformHandler.ListChaosResults)
		r.Get(prefix+"/clusters/{id}/chaos", platformHandler.ListChaosResults)
		r.With(requireAuth, requireOperator, requireOrg).Post(prefix+"/clusters/{id}/chaos", platformHandler.RecordChaosResult)
		r.Get(prefix+"/notifications", platformHandler.ListNotifications)
		r.With(requireAuth).Get(prefix+"/audit", platformHandler.ListAuditLogs)
		r.With(requireAuth).Get(prefix+"/audit/export", platformHandler.ExportAuditLogs)
	}

	registerSaaSRoutes("/api")
	registerSaaSRoutes("/api/v1")

	return &Server{
		cfg:          cfg,
		logger:       logger,
		pg:           pg,
		router:       r,
		monEngine:    monEngine,
		detectEngine: detectEngine,
		coord:        coord,
		fencer:       fencer,
		failoverEng:  failoverEng,
		recoveryEng:  recoveryEng,
	}
}

// Router returns the underlying http.Handler.
func (s *Server) Router() http.Handler {
	return s.router
}

// Start launches the HTTP server and handles graceful shutdown when context is cancelled.
func (s *Server) Start(ctx context.Context) error {
	addr := ":" + s.cfg.Port
	if s.cfg.Port == "" {
		addr = ":8080"
	}

	// Start monitoring background engine
	if s.monEngine != nil {
		if err := s.monEngine.Start(ctx); err != nil {
			s.logger.Warn("could not start monitoring background engine", slog.Any("error", err))
		}
	}

	// Start failure detection background engine
	if s.detectEngine != nil {
		if err := s.detectEngine.Start(ctx); err != nil {
			s.logger.Warn("could not start failure detection background engine", slog.Any("error", err))
		}
	}

	// Start distributed coordination engine (etcd leader election & leases)
	if s.coord != nil {
		if err := s.coord.Start(ctx); err != nil {
			s.logger.Warn("could not start distributed coordination engine", slog.Any("error", err))
		}
	}

	// Start failover engine (Prompt 6)
	if s.failoverEng != nil {
		if err := s.failoverEng.Start(ctx); err != nil {
			s.logger.Warn("could not start failover engine", slog.Any("error", err))
		}
	}

	// Start recovery orchestration engine (Prompt 7)
	if s.recoveryEng != nil {
		if err := s.recoveryEng.Start(ctx); err != nil {
			s.logger.Warn("could not start recovery orchestration engine", slog.Any("error", err))
		}
	}

	httpServer := &http.Server{
		Addr:         addr,
		Handler:      s.router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		s.logger.Info("starting HTTP server", slog.String("addr", addr), slog.String("env", s.cfg.Environment))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		if s.recoveryEng != nil {
			_ = s.recoveryEng.Stop()
		}
		if s.failoverEng != nil {
			_ = s.failoverEng.Stop()
		}
		if s.coord != nil {
			_ = s.coord.Stop()
		}
		if s.detectEngine != nil {
			_ = s.detectEngine.Stop()
		}
		if s.monEngine != nil {
			s.monEngine.Stop()
		}
		return fmt.Errorf("server listen error: %w", err)
	case <-ctx.Done():
		s.logger.Info("shutting down HTTP server gracefully")
		if s.recoveryEng != nil {
			_ = s.recoveryEng.Stop()
		}
		if s.failoverEng != nil {
			_ = s.failoverEng.Stop()
		}
		if s.coord != nil {
			_ = s.coord.Stop()
		}
		if s.detectEngine != nil {
			_ = s.detectEngine.Stop()
		}
		if s.monEngine != nil {
			s.monEngine.Stop()
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("server graceful shutdown error: %w", err)
		}
		s.logger.Info("HTTP server stopped cleanly")
	}

	return nil
}
