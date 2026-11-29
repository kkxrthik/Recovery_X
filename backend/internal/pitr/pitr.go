package pitr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/consistency"
)

var (
	ErrNotImplemented               = errors.New("not implemented")
	ErrNoBackupsAvailable           = errors.New("no verified backups available in pgBackRest repository")
	ErrTimestampBeforeEarliest      = errors.New("requested recovery timestamp precedes earliest verified backup")
	ErrTimestampInFuture            = errors.New("requested recovery timestamp is in the future")
	ErrMissingWALArchive            = errors.New("WAL archive range is missing or incomplete for requested point-in-time")
	ErrProductionOverwriteForbidden = errors.New("PITR cannot overwrite active production primary without explicit approval")
	ErrRestoreFailed                = errors.New("pgBackRest restore failed")
	ErrVerificationFailed           = errors.New("restored database failed availability or consistency verification")
)

const (
	DefaultIsolatedContainer = "recoverx-postgres-pitr"
	DefaultIsolatedVolume    = "recoverx-pitr-data"
	DefaultIsolatedPort      = 5499
	DefaultNetwork           = "deploy_recoverx-net"
	DefaultPostgresImage     = "deploy-pgbackrest:latest"
)

// RecoveryPointsReport describes all recoverable backups and valid WAL archive boundaries.
type RecoveryPointsReport struct {
	ClusterID               string                   `json:"cluster_id"`
	Stanza                  string                   `json:"stanza"`
	Backups                 []*backup.BackupMetadata `json:"backups"`
	EarliestRecoverableTime *time.Time               `json:"earliest_recoverable_time,omitempty"`
	LatestRecoverableTime   *time.Time               `json:"latest_recoverable_time,omitempty"`
	MinArchivedWAL          string                   `json:"min_archived_wal,omitempty"`
	MaxArchivedWAL          string                   `json:"max_archived_wal,omitempty"`
	ArchiveHealthy          bool                     `json:"archive_healthy"`
	CheckedAt               time.Time                `json:"checked_at"`
}

// PITRRequest defines parameters for Point-in-Time Recovery into an isolated target.
type PITRRequest struct {
	TargetTime               *time.Time                   `json:"target_time,omitempty"`
	TargetLSN                string                       `json:"target_lsn,omitempty"`
	BackupID                 string                       `json:"backup_id,omitempty"`
	IsolatedPort             int                          `json:"isolated_port,omitempty"`
	RequiredTables           []string                     `json:"required_tables,omitempty"`
	IntegrityChecks          []consistency.IntegrityCheck `json:"integrity_checks,omitempty"`
	OverwriteProduction      bool                         `json:"overwrite_production,omitempty"`
	ApproveProductionReplace bool                         `json:"approve_production_replace,omitempty"`
	Reason                   string                       `json:"reason,omitempty"`
}

// PITRResult records the full outcome and evidence of an isolated PITR execution.
type PITRResult struct {
	Success              bool                           `json:"success"`
	IsolatedContainer    string                         `json:"isolated_container"`
	IsolatedHost         string                         `json:"isolated_host"`
	IsolatedPort         int                            `json:"isolated_port"`
	BackupUsed           string                         `json:"backup_used"`
	BackupTimestamp      time.Time                      `json:"backup_timestamp"`
	RequestedTargetTime  *time.Time                     `json:"requested_target_time,omitempty"`
	VerifiedRecoveryLSN  string                         `json:"verified_recovery_lsn"`
	VerifiedTimeline     int                            `json:"verified_timeline"`
	ConsistencyReport    *consistency.ConsistencyReport `json:"consistency_report,omitempty"`
	DataLossExposure     string                         `json:"data_loss_exposure"`
	DurationMs           int64                          `json:"duration_ms"`
	ErrorMessage         string                         `json:"error_message,omitempty"`
}

// TimeRange represents legacy PITR boundaries.
type TimeRange struct {
	Earliest time.Time
	Latest   time.Time
}

// PITRManager manages Point-in-Time Recovery validation, isolated restoration, and verification.
type PITRManager interface {
	GetRecoveryPoints(ctx context.Context, clusterID string) (*RecoveryPointsReport, error)
	ValidateTarget(ctx context.Context, req PITRRequest) (*RecoveryPointsReport, *backup.BackupMetadata, error)
	ExecuteIsolatedPITR(ctx context.Context, clusterID string, req PITRRequest, recoveryID *uuid.UUID) (*PITRResult, error)
}

// CommandRunner allows mocking Docker/pgBackRest commands in unit tests.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type defaultRunner struct{}

func (d *defaultRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

type manager struct {
	logger     *slog.Logger
	backupMgr  backup.BackupManager
	verifier   consistency.Verifier
	runner     CommandRunner
	stanza     string
}

// NewManager creates a production PITRManager backed by pgBackRest and ConsistencyVerifier.
func NewManager(
	logger *slog.Logger,
	backupMgr backup.BackupManager,
	verifier consistency.Verifier,
	runner CommandRunner,
) PITRManager {
	if logger == nil {
		logger = slog.Default()
	}
	if runner == nil {
		runner = &defaultRunner{}
	}
	return &manager{
		logger:    logger.With(slog.String("component", "pitr_manager")),
		backupMgr: backupMgr,
		verifier:  verifier,
		runner:    runner,
		stanza:    "recoverx",
	}
}

// GetRecoveryPoints lists verified backups and valid WAL archive boundaries.
func (m *manager) GetRecoveryPoints(ctx context.Context, clusterID string) (*RecoveryPointsReport, error) {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	now := time.Now().UTC()
	report := &RecoveryPointsReport{
		ClusterID: clusterID,
		Stanza:    m.stanza,
		CheckedAt: now,
	}

	if m.backupMgr != nil {
		backups, err := m.backupMgr.ListBackups(ctx)
		if err == nil {
			for _, bk := range backups {
				if bk.Verified || bk.Status == "completed" || bk.Status == "verified" {
					report.Backups = append(report.Backups, bk)
				}
			}
		}

		integrity, err := m.backupMgr.VerifyIntegrity(ctx)
		if err == nil && integrity != nil {
			report.MinArchivedWAL = integrity.MinArchivedWAL
			report.MaxArchivedWAL = integrity.MaxArchivedWAL
			report.ArchiveHealthy = integrity.Healthy
		}

		archStatus, err := m.backupMgr.GetArchiveStatus(ctx)
		if err == nil && archStatus != nil {
			if archStatus.Healthy && !archStatus.LastArchivedTime.IsZero() {
				t := archStatus.LastArchivedTime
				report.LatestRecoverableTime = &t
			}
		}
	}

	if len(report.Backups) > 0 {
		earliest := report.Backups[0].CompletedAt
		latestBackup := report.Backups[0].CompletedAt
		for _, bk := range report.Backups {
			if bk.CompletedAt.Before(earliest) {
				earliest = bk.CompletedAt
			}
			if bk.CompletedAt.After(latestBackup) {
				latestBackup = bk.CompletedAt
			}
		}
		report.EarliestRecoverableTime = &earliest
		if report.LatestRecoverableTime == nil || latestBackup.After(*report.LatestRecoverableTime) {
			report.LatestRecoverableTime = &latestBackup
		}
		if report.ArchiveHealthy {
			t := time.Now().UTC()
			report.LatestRecoverableTime = &t
		}
	}

	return report, nil
}

// ValidateTarget checks safety rules, backup availability, WAL archive completeness, and timestamp validity.
func (m *manager) ValidateTarget(ctx context.Context, req PITRRequest) (*RecoveryPointsReport, *backup.BackupMetadata, error) {
	if req.OverwriteProduction && !req.ApproveProductionReplace {
		return nil, nil, ErrProductionOverwriteForbidden
	}

	points, err := m.GetRecoveryPoints(ctx, "recoverx-default")
	if err != nil {
		return nil, nil, err
	}
	if len(points.Backups) == 0 {
		return points, nil, ErrNoBackupsAvailable
	}

	// Select appropriate base backup (latest backup completed at or before target time)
	var chosen *backup.BackupMetadata
	if req.BackupID != "" {
		for _, bk := range points.Backups {
			if bk.ID == req.BackupID {
				chosen = bk
				break
			}
		}
		if chosen == nil {
			return points, nil, fmt.Errorf("%w: backup %s not found", ErrNoBackupsAvailable, req.BackupID)
		}
	}

	if req.TargetTime != nil {
		target := req.TargetTime.UTC()
		now := time.Now().UTC()

		if target.After(now.Add(5 * time.Second)) {
			return points, nil, fmt.Errorf("%w: target %s > now %s", ErrTimestampInFuture, target.Format(time.RFC3339), now.Format(time.RFC3339))
		}
		if points.EarliestRecoverableTime != nil && target.Before(*points.EarliestRecoverableTime) {
			return points, nil, fmt.Errorf("%w: target %s < earliest backup %s",
				ErrTimestampBeforeEarliest, target.Format(time.RFC3339), points.EarliestRecoverableTime.Format(time.RFC3339))
		}

		// Pick the most recent backup taken before or at target time
		if chosen == nil {
			for _, bk := range points.Backups {
				if !bk.CompletedAt.After(target) {
					if chosen == nil || bk.CompletedAt.After(chosen.CompletedAt) {
						chosen = bk
					}
				}
			}
		}
		if chosen == nil {
			return points, nil, ErrTimestampBeforeEarliest
		}

		// If target is strictly after backup completion, WAL archives must exist!
		if target.After(chosen.CompletedAt.Add(1*time.Second)) && points.MinArchivedWAL == "" && !points.ArchiveHealthy {
			return points, chosen, fmt.Errorf("%w: no archived WAL segments found after backup %s", ErrMissingWALArchive, chosen.ID)
		}
	} else if chosen == nil {
		// Default to latest backup
		chosen = points.Backups[len(points.Backups)-1]
	}

	return points, chosen, nil
}

// ExecuteIsolatedPITR restores a base backup and replays WAL to the target point inside an isolated container.
// NEVER touches or overwrites the active production primary.
func (m *manager) ExecuteIsolatedPITR(
	ctx context.Context,
	clusterID string,
	req PITRRequest,
	recoveryID *uuid.UUID,
) (*PITRResult, error) {
	start := time.Now().UTC()
	port := req.IsolatedPort
	if port == 0 {
		port = DefaultIsolatedPort
	}

	res := &PITRResult{
		IsolatedContainer:   DefaultIsolatedContainer,
		IsolatedHost:        DefaultIsolatedContainer,
		IsolatedPort:        port,
		RequestedTargetTime: req.TargetTime,
	}

	// 1. Validate backup & WAL archive range
	_, chosenBackup, err := m.ValidateTarget(ctx, req)
	if err != nil {
		res.ErrorMessage = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res, err
	}
	res.BackupUsed = chosenBackup.ID
	res.BackupTimestamp = chosenBackup.CompletedAt

	m.logger.Info("starting isolated PITR restore",
		slog.String("backup_id", chosenBackup.ID),
		slog.Int("isolated_port", port),
		slog.Any("target_time", req.TargetTime),
	)

	// 2. Clean up any prior isolated PITR container/volume
	_, _ = m.runner.Run(ctx, "docker", "rm", "-f", DefaultIsolatedContainer)
	_, _ = m.runner.Run(ctx, "docker", "volume", "rm", "-f", DefaultIsolatedVolume)
	if out, err := m.runner.Run(ctx, "docker", "volume", "create", DefaultIsolatedVolume); err != nil {
		res.ErrorMessage = fmt.Sprintf("create isolated volume: %v (%s)", err, string(out))
		res.DurationMs = time.Since(start).Milliseconds()
		return res, fmt.Errorf("%w: %s", ErrRestoreFailed, res.ErrorMessage)
	}

	// Ensure postgres user owns /var/lib/postgresql/data inside the new volume
	_, _ = m.runner.Run(ctx, "docker", "run", "--rm",
		"-v", DefaultIsolatedVolume+":/var/lib/postgresql/data",
		DefaultPostgresImage,
		"bash", "-c", "chown -R postgres:postgres /var/lib/postgresql/data && chmod 0700 /var/lib/postgresql/data",
	)

	// 3. Build pgBackRest restore command
	pgbackrestArgs := []string{
		"--stanza=" + m.stanza,
		"--set=" + chosenBackup.ID,
		"--delta",
		"--target-action=promote",
	}
	if req.TargetTime != nil {
		pgbackrestArgs = append(pgbackrestArgs,
			"--type=time",
			"--target="+req.TargetTime.UTC().Format("2006-01-02 15:04:05.000000+00"),
		)
	} else if req.TargetLSN != "" {
		pgbackrestArgs = append(pgbackrestArgs,
			"--type=lsn",
			"--target="+req.TargetLSN,
		)
	} else {
		pgbackrestArgs = append(pgbackrestArgs, "--type=immediate")
	}
	pgbackrestArgs = append(pgbackrestArgs, "restore")

	restoreCmd := append([]string{
		"run", "--rm", "-u", "postgres",
		"--volumes-from", "recoverx-pgbackrest",
		"-v", DefaultIsolatedVolume + ":/var/lib/postgresql/data",
		DefaultPostgresImage,
		"pgbackrest",
	}, pgbackrestArgs...)

	if out, err := m.runner.Run(ctx, "docker", restoreCmd...); err != nil {
		res.ErrorMessage = fmt.Sprintf("pgbackrest restore failed: %v (%s)", err, strings.TrimSpace(string(out)))
		res.DurationMs = time.Since(start).Milliseconds()
		return res, fmt.Errorf("%w: %s", ErrRestoreFailed, res.ErrorMessage)
	}

	// 4. Start isolated PostgreSQL instance to replay WAL up to target and promote
	startArgs := []string{
		"run", "-d",
		"--name", DefaultIsolatedContainer,
		"--network", DefaultNetwork,
		"-p", fmt.Sprintf("%d:5432", port),
		"--volumes-from", "recoverx-pgbackrest",
		"-v", DefaultIsolatedVolume + ":/var/lib/postgresql/data",
		"-u", "postgres",
		DefaultPostgresImage,
		"postgres",
		"-c", "port=5432",
		"-c", "listen_addresses=*",
		"-c", "max_connections=200",
		"-c", "synchronous_standby_names=",
		"-c", "archive_mode=off",
	}
	if out, err := m.runner.Run(ctx, "docker", startArgs...); err != nil {
		res.ErrorMessage = fmt.Sprintf("failed to start isolated PITR postgres: %v (%s)", err, strings.TrimSpace(string(out)))
		res.DurationMs = time.Since(start).Milliseconds()
		return res, fmt.Errorf("%w: %s", ErrRestoreFailed, res.ErrorMessage)
	}

	// 5. Wait for WAL replay & promotion completion inside isolated container
	lsn, timeline, err := m.waitForIsolatedPromotion(ctx, DefaultIsolatedContainer, 5432, 45*time.Second)
	if err != nil {
		res.ErrorMessage = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res, fmt.Errorf("%w: %v", ErrVerificationFailed, err)
	}
	res.VerifiedRecoveryLSN = lsn
	res.VerifiedTimeline = timeline

	// 6. Run Consistency Verification against the isolated restored database
	if m.verifier != nil {
		rep, vErr := m.verifier.VerifyRestoredInstance(
			ctx, clusterID, DefaultIsolatedContainer, 5432,
			req.RequiredTables, req.IntegrityChecks, recoveryID,
		)
		res.ConsistencyReport = rep
		if vErr != nil || (rep != nil && !rep.OverallConsistent) {
			res.Success = false
			res.ErrorMessage = "isolated PITR database failed consistency verification"
			if rep != nil {
				res.ErrorMessage = rep.Summary
			}
			res.DurationMs = time.Since(start).Milliseconds()
			return res, fmt.Errorf("%w: %s", ErrVerificationFailed, res.ErrorMessage)
		}
	}

	res.Success = true
	if req.TargetTime != nil {
		res.DataLossExposure = fmt.Sprintf("recovered to requested target %s (backup=%s)",
			req.TargetTime.UTC().Format(time.RFC3339), chosenBackup.ID)
	} else {
		res.DataLossExposure = fmt.Sprintf("recovered to backup %s stop LSN %s", chosenBackup.ID, lsn)
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

func (m *manager) waitForIsolatedPromotion(ctx context.Context, host string, port int, timeout time.Duration) (string, int, error) {
	deadline := time.Now().Add(timeout)
	connStr := fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:%d/recoverx?sslmode=disable", host, port)

	for time.Now().Before(deadline) {
		pCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, err := pgx.Connect(pCtx, connStr)
		cancel()
		if err != nil {
			time.Sleep(1 * time.Second)
			continue
		}

		var inRecovery bool
		var lsn string
		var timeline int
		qCtx, qCancel := context.WithTimeout(ctx, 2*time.Second)
		qErr := conn.QueryRow(qCtx, `
			SELECT pg_is_in_recovery(),
			       CASE WHEN pg_is_in_recovery() THEN COALESCE(pg_last_wal_replay_lsn()::text, '0/0')
			            ELSE pg_current_wal_lsn()::text END,
			       (SELECT timeline_id FROM pg_control_checkpoint())
		`).Scan(&inRecovery, &lsn, &timeline)
		qCancel()
		_ = conn.Close(ctx)

		if qErr == nil && !inRecovery {
			return lsn, timeline, nil
		}
		time.Sleep(1 * time.Second)
	}
	return "", 0, fmt.Errorf("isolated PITR instance %s:%d did not complete WAL replay and promote within %s", host, port, timeout)
}
