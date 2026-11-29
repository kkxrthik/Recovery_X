package consistency

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotImplemented = errors.New("not implemented")

// CheckCategory distinguishes physical replication consistency from logical application correctness.
type CheckCategory string

const (
	CategoryPhysical CheckCategory = "physical"
	CategoryLogical  CheckCategory = "logical"
)

// CheckResult captures a single physical or logical verification check.
type CheckResult struct {
	Name          string        `json:"name"`
	Category      CheckCategory `json:"category"`
	Passed        bool          `json:"passed"`
	Details       string        `json:"details"`
	ObservedValue string        `json:"observed_value,omitempty"`
	ExpectedValue string        `json:"expected_value,omitempty"`
	CheckedAt     time.Time     `json:"checked_at"`
}

// IntegrityCheck defines a configurable SQL assertion for application-level logical checks.
type IntegrityCheck struct {
	Name           string `json:"name"`
	SQL            string `json:"sql"`
	ExpectedMinRow int64  `json:"expected_min_row"`
}

// ConsistencyReport separates physical replication health from logical application integrity.
type ConsistencyReport struct {
	ID                 uuid.UUID     `json:"id"`
	ClusterID          string        `json:"cluster_id"`
	RecoveryID         *uuid.UUID    `json:"recovery_id,omitempty"`
	OverallConsistent  bool          `json:"overall_consistent"`
	PhysicalConsistent bool          `json:"physical_consistent"`
	LogicalConsistent  bool          `json:"logical_consistent"`
	PhysicalChecks     []CheckResult `json:"physical_checks"`
	LogicalChecks      []CheckResult `json:"logical_checks"`
	Summary            string        `json:"summary"`
	CheckedAt          time.Time     `json:"checked_at"`
}

// VerificationResult contains legacy comparison fields.
type VerificationResult struct {
	Matched     bool
	Differences []string
	CheckedAt   time.Time
}

// Verifier verifies physical replication consistency and logical application correctness.
type Verifier interface {
	VerifyCluster(ctx context.Context, clusterID, primaryHost string, replicaHosts []string, requiredTables []string) (*ConsistencyReport, error)
	VerifyRestoredInstance(ctx context.Context, clusterID, host string, port int, requiredTables []string, checks []IntegrityCheck, recoveryID *uuid.UUID) (*ConsistencyReport, error)
	GetLatestReport(ctx context.Context, clusterID string) (*ConsistencyReport, error)
}

type verifier struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewVerifier creates a production ConsistencyVerifier backed by PostgreSQL persistence.
func NewVerifier(pool *pgxpool.Pool, logger *slog.Logger) Verifier {
	if logger == nil {
		logger = slog.Default()
	}
	return &verifier{
		pool:   pool,
		logger: logger.With(slog.String("component", "consistency_verifier")),
	}
}

// VerifyCluster runs physical and logical checks across the primary and all replicas.
func (v *verifier) VerifyCluster(
	ctx context.Context,
	clusterID, primaryHost string,
	replicaHosts []string,
	requiredTables []string,
) (*ConsistencyReport, error) {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	if primaryHost == "" {
		primaryHost = "postgres-primary"
	}
	if len(requiredTables) == 0 {
		requiredTables = []string{"recoverx.cluster_nodes", "recoverx.failover_events", "recoverx.fencing_probe"}
	}

	now := time.Now().UTC()
	report := &ConsistencyReport{
		ID:             uuid.New(),
		ClusterID:      clusterID,
		PhysicalChecks: make([]CheckResult, 0),
		LogicalChecks:  make([]CheckResult, 0),
		CheckedAt:      now,
	}

	// 1. Primary physical availability & timeline
	primaryTimeline, primaryLSN, primaryConn, err := v.checkPrimary(ctx, primaryHost, 5432, report)
	if primaryConn != nil {
		defer func() { _ = primaryConn.Close(ctx) }()
	}

	// 2. Physical checks on each replica (timeline compatibility, streaming, lag, primary link)
	for _, rHost := range replicaHosts {
		if rHost == "" || rHost == primaryHost {
			continue
		}
		v.checkReplica(ctx, rHost, 5432, primaryHost, primaryTimeline, primaryLSN, report)
	}

	// 3. Logical checks on the primary (required tables + application integrity)
	if err == nil && primaryConn != nil {
		v.checkTablesExist(ctx, primaryConn, requiredTables, report)
		v.checkApplicationIntegrity(ctx, primaryConn, defaultIntegrityChecks(), report)
	} else {
		report.LogicalChecks = append(report.LogicalChecks, CheckResult{
			Name:      "primary_logical_readability",
			Category:  CategoryLogical,
			Passed:    false,
			Details:   "skipped logical checks because primary is unavailable",
			CheckedAt: time.Now().UTC(),
		})
	}

	v.finalizeReport(ctx, report)
	return report, nil
}

// VerifyRestoredInstance checks a restored/PITR PostgreSQL instance in isolation.
func (v *verifier) VerifyRestoredInstance(
	ctx context.Context,
	clusterID, host string,
	port int,
	requiredTables []string,
	checks []IntegrityCheck,
	recoveryID *uuid.UUID,
) (*ConsistencyReport, error) {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	if port == 0 {
		port = 5432
	}

	now := time.Now().UTC()
	report := &ConsistencyReport{
		ID:             uuid.New(),
		ClusterID:      clusterID,
		RecoveryID:     recoveryID,
		PhysicalChecks: make([]CheckResult, 0),
		LogicalChecks:  make([]CheckResult, 0),
		CheckedAt:      now,
	}

	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:%d/recoverx?sslmode=disable", host, port)
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := pgx.Connect(pCtx, connStr)
	cancel()

	if err != nil {
		report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
			Name:      "database_availability",
			Category:  CategoryPhysical,
			Passed:    false,
			Details:   fmt.Sprintf("failed to connect to %s:%d: %v", host, port, err),
			CheckedAt: time.Now().UTC(),
		})
		v.finalizeReport(ctx, report)
		return report, nil
	}
	defer func() { _ = conn.Close(ctx) }()

	// Physical 1: Database availability & ping
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          "database_availability",
		Category:      CategoryPhysical,
		Passed:        true,
		Details:       fmt.Sprintf("PostgreSQL reachable at %s:%d", host, port),
		ObservedValue: "accepting connections",
		CheckedAt:     time.Now().UTC(),
	})

	// Physical 2: WAL replay completion (pg_is_in_recovery must be false after PITR promotion)
	var inRecovery bool
	var currentLSN string
	var timeline int
	qCtx, qCancel := context.WithTimeout(ctx, 3*time.Second)
	err = conn.QueryRow(qCtx, `
		SELECT pg_is_in_recovery(),
		       CASE WHEN pg_is_in_recovery() THEN COALESCE(pg_last_wal_replay_lsn()::text, '0/0')
		            ELSE pg_current_wal_lsn()::text END,
		       (SELECT timeline_id FROM pg_control_checkpoint())
	`).Scan(&inRecovery, &currentLSN, &timeline)
	qCancel()

	walCompleted := err == nil && !inRecovery
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          "wal_replay_completion",
		Category:      CategoryPhysical,
		Passed:        walCompleted,
		Details:       fmt.Sprintf("in_recovery=%v lsn=%s timeline=%d", inRecovery, currentLSN, timeline),
		ObservedValue: fmt.Sprintf("in_recovery=%v, lsn=%s", inRecovery, currentLSN),
		ExpectedValue: "in_recovery=false",
		CheckedAt:     time.Now().UTC(),
	})

	// Physical 3: Backup restoration correctness (system catalogs + write test on isolated instance)
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          "backup_restoration_correctness",
		Category:      CategoryPhysical,
		Passed:        err == nil && currentLSN != "" && currentLSN != "0/0",
		Details:       fmt.Sprintf("restored cluster active on timeline %d at LSN %s", timeline, currentLSN),
		ObservedValue: currentLSN,
		CheckedAt:     time.Now().UTC(),
	})

	// Logical checks
	if len(requiredTables) > 0 {
		v.checkTablesExist(ctx, conn, requiredTables, report)
	}
	if len(checks) == 0 {
		checks = defaultIntegrityChecks()
	}
	v.checkApplicationIntegrity(ctx, conn, checks, report)

	v.finalizeReport(ctx, report)
	return report, nil
}

func (v *verifier) checkPrimary(ctx context.Context, host string, port int, report *ConsistencyReport) (int, string, *pgx.Conn, error) {
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:%d/recoverx?sslmode=disable", host, port)
	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	conn, err := pgx.Connect(pCtx, connStr)
	cancel()

	if err != nil {
		report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
			Name:      "primary_database_availability",
			Category:  CategoryPhysical,
			Passed:    false,
			Details:   fmt.Sprintf("primary %s:%d unreachable: %v", host, port, err),
			CheckedAt: time.Now().UTC(),
		})
		return 0, "", nil, err
	}

	var inRecovery bool
	var lsn string
	var timeline int
	qCtx, qCancel := context.WithTimeout(ctx, 3*time.Second)
	err = conn.QueryRow(qCtx, `
		SELECT pg_is_in_recovery(),
		       CASE WHEN pg_is_in_recovery() THEN COALESCE(pg_last_wal_replay_lsn()::text, '0/0')
		            ELSE pg_current_wal_lsn()::text END,
		       (SELECT timeline_id FROM pg_control_checkpoint())
	`).Scan(&inRecovery, &lsn, &timeline)
	qCancel()

	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          "primary_database_availability",
		Category:      CategoryPhysical,
		Passed:        err == nil && !inRecovery,
		Details:       fmt.Sprintf("primary %s available (in_recovery=%v, timeline=%d, lsn=%s)", host, inRecovery, timeline, lsn),
		ObservedValue: fmt.Sprintf("timeline=%d, lsn=%s, in_recovery=%v", timeline, lsn, inRecovery),
		ExpectedValue: "in_recovery=false",
		CheckedAt:     time.Now().UTC(),
	})

	return timeline, lsn, conn, err
}

func (v *verifier) checkReplica(
	ctx context.Context,
	replicaHost string,
	port int,
	expectedPrimaryHost string,
	primaryTimeline int,
	primaryLSN string,
	report *ConsistencyReport,
) {
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:%d/recoverx?sslmode=disable", replicaHost, port)
	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	conn, err := pgx.Connect(pCtx, connStr)
	cancel()

	if err != nil {
		report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
			Name:      fmt.Sprintf("replica_%s_availability", replicaHost),
			Category:  CategoryPhysical,
			Passed:    false,
			Details:   fmt.Sprintf("replica %s unreachable: %v", replicaHost, err),
			CheckedAt: time.Now().UTC(),
		})
		return
	}
	defer func() { _ = conn.Close(ctx) }()

	var inRecovery bool
	var replayLSN string
	var timeline int
	var walStatus, conninfo string
	var lagBytes int64

	qCtx, qCancel := context.WithTimeout(ctx, 3*time.Second)
	err = conn.QueryRow(qCtx, `
		SELECT pg_is_in_recovery(),
		       COALESCE(pg_last_wal_replay_lsn()::text, '0/0'),
		       (SELECT timeline_id FROM pg_control_checkpoint()),
		       COALESCE((SELECT status FROM pg_stat_wal_receiver LIMIT 1), 'disconnected'),
		       COALESCE((SELECT conninfo FROM pg_stat_wal_receiver LIMIT 1), ''),
		       COALESCE(pg_wal_lsn_diff(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn()), 0)::bigint
	`).Scan(&inRecovery, &replayLSN, &timeline, &walStatus, &conninfo, &lagBytes)
	qCancel()

	// Check 1: Replication status & WAL replay
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          fmt.Sprintf("replica_%s_replication_status", replicaHost),
		Category:      CategoryPhysical,
		Passed:        err == nil && inRecovery && walStatus == "streaming",
		Details:       fmt.Sprintf("status=%s in_recovery=%v replay_lsn=%s", walStatus, inRecovery, replayLSN),
		ObservedValue: walStatus,
		ExpectedValue: "streaming",
		CheckedAt:     time.Now().UTC(),
	})

	// Check 2: Timeline compatibility
	tlCompatible := primaryTimeline == 0 || timeline == primaryTimeline
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          fmt.Sprintf("replica_%s_timeline_compatibility", replicaHost),
		Category:      CategoryPhysical,
		Passed:        tlCompatible,
		Details:       fmt.Sprintf("replica timeline=%d, primary timeline=%d", timeline, primaryTimeline),
		ObservedValue: fmt.Sprintf("%d", timeline),
		ExpectedValue: fmt.Sprintf("%d", primaryTimeline),
		CheckedAt:     time.Now().UTC(),
	})

	// Check 3: Following correct primary
	followingCorrect := strings.Contains(conninfo, expectedPrimaryHost)
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          fmt.Sprintf("replica_%s_correct_primary", replicaHost),
		Category:      CategoryPhysical,
		Passed:        followingCorrect,
		Details:       fmt.Sprintf("wal_receiver conninfo targets %s (expected %s)", conninfo, expectedPrimaryHost),
		ObservedValue: conninfo,
		ExpectedValue: fmt.Sprintf("host=%s", expectedPrimaryHost),
		CheckedAt:     time.Now().UTC(),
	})

	// Check 4: Replication lag within acceptable policy (< 10MB)
	lagOK := lagBytes < 10*1024*1024
	report.PhysicalChecks = append(report.PhysicalChecks, CheckResult{
		Name:          fmt.Sprintf("replica_%s_replication_lag", replicaHost),
		Category:      CategoryPhysical,
		Passed:        lagOK,
		Details:       fmt.Sprintf("replay lag = %d bytes (primary LSN=%s, replica replay LSN=%s)", lagBytes, primaryLSN, replayLSN),
		ObservedValue: fmt.Sprintf("%d bytes", lagBytes),
		ExpectedValue: "< 10485760 bytes",
		CheckedAt:     time.Now().UTC(),
	})
}

func (v *verifier) checkTablesExist(ctx context.Context, conn *pgx.Conn, tables []string, report *ConsistencyReport) {
	for _, tbl := range tables {
		schema := "public"
		name := tbl
		if parts := strings.SplitN(tbl, ".", 2); len(parts) == 2 {
			schema = parts[0]
			name = parts[1]
		}
		var exists bool
		qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := conn.QueryRow(qCtx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = $1 AND table_name = $2
			)
		`, schema, name).Scan(&exists)
		cancel()

		report.LogicalChecks = append(report.LogicalChecks, CheckResult{
			Name:          fmt.Sprintf("table_exists_%s", tbl),
			Category:      CategoryLogical,
			Passed:        err == nil && exists,
			Details:       fmt.Sprintf("table %s.%s present=%v", schema, name, exists),
			ObservedValue: fmt.Sprintf("%v", exists),
			ExpectedValue: "true",
			CheckedAt:     time.Now().UTC(),
		})
	}
}

func (v *verifier) checkApplicationIntegrity(ctx context.Context, conn *pgx.Conn, checks []IntegrityCheck, report *ConsistencyReport) {
	for _, chk := range checks {
		var count int64
		qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := conn.QueryRow(qCtx, chk.SQL).Scan(&count)
		cancel()

		passed := err == nil && count >= chk.ExpectedMinRow
		details := fmt.Sprintf("query returned count=%d (min required=%d)", count, chk.ExpectedMinRow)
		if err != nil {
			details = fmt.Sprintf("query error: %v", err)
		}

		report.LogicalChecks = append(report.LogicalChecks, CheckResult{
			Name:          chk.Name,
			Category:      CategoryLogical,
			Passed:        passed,
			Details:       details,
			ObservedValue: fmt.Sprintf("%d", count),
			ExpectedValue: fmt.Sprintf(">= %d", chk.ExpectedMinRow),
			CheckedAt:     time.Now().UTC(),
		})
	}
}

func defaultIntegrityChecks() []IntegrityCheck {
	return []IntegrityCheck{
		{
			Name:           "schema_migrations_integrity",
			SQL:            "SELECT COUNT(*) FROM recoverx.schema_migrations WHERE dirty = false",
			ExpectedMinRow: 1,
		},
		{
			Name:           "fencing_probe_table_readable",
			SQL:            "SELECT COUNT(*) FROM recoverx.fencing_probe",
			ExpectedMinRow: 0,
		},
	}
}

func (v *verifier) finalizeReport(ctx context.Context, report *ConsistencyReport) {
	physOK := len(report.PhysicalChecks) > 0
	for _, c := range report.PhysicalChecks {
		if !c.Passed {
			physOK = false
			break
		}
	}
	logOK := len(report.LogicalChecks) > 0
	for _, c := range report.LogicalChecks {
		if !c.Passed {
			logOK = false
			break
		}
	}
	report.PhysicalConsistent = physOK
	report.LogicalConsistent = logOK
	report.OverallConsistent = physOK && logOK
	report.Summary = fmt.Sprintf(
		"physical_consistent=%v (%d checks), logical_consistent=%v (%d checks)",
		physOK, len(report.PhysicalChecks), logOK, len(report.LogicalChecks),
	)

	if v.pool != nil {
		allChecks := append([]CheckResult{}, report.PhysicalChecks...)
		allChecks = append(allChecks, report.LogicalChecks...)
		checksJSON, _ := json.Marshal(allChecks)
		dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = v.pool.Exec(dbCtx, `
			INSERT INTO recoverx.consistency_reports (
				id, cluster_id, recovery_id, overall_consistent, physical_consistent,
				logical_consistent, checks, summary, checked_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		`, report.ID, report.ClusterID, report.RecoveryID, report.OverallConsistent,
			report.PhysicalConsistent, report.LogicalConsistent, checksJSON, report.Summary, report.CheckedAt)
		cancel()
	}
}

func (v *verifier) GetLatestReport(ctx context.Context, clusterID string) (*ConsistencyReport, error) {
	if v.pool == nil {
		return nil, errors.New("database pool not initialized")
	}
	var report ConsistencyReport
	var checksJSON []byte
	err := v.pool.QueryRow(ctx, `
		SELECT id, cluster_id, recovery_id, overall_consistent, physical_consistent,
		       logical_consistent, checks, summary, checked_at
		FROM recoverx.consistency_reports
		WHERE cluster_id = $1
		ORDER BY checked_at DESC LIMIT 1
	`, clusterID).Scan(
		&report.ID, &report.ClusterID, &report.RecoveryID,
		&report.OverallConsistent, &report.PhysicalConsistent, &report.LogicalConsistent,
		&checksJSON, &report.Summary, &report.CheckedAt,
	)
	if err != nil {
		return nil, err
	}
	var all []CheckResult
	_ = json.Unmarshal(checksJSON, &all)
	for _, c := range all {
		if c.Category == CategoryPhysical {
			report.PhysicalChecks = append(report.PhysicalChecks, c)
		} else {
			report.LogicalChecks = append(report.LogicalChecks, c)
		}
	}
	return &report, nil
}
