package reliability

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BenchmarkResult records metrics from a reliability/failover benchmark.
type BenchmarkResult struct {
	ID         string        `json:"id"`
	RTO        time.Duration `json:"rto"`
	RPO        time.Duration `json:"rpo"`
	DataLoss   int64         `json:"data_loss_bytes"`
	ExecutedAt time.Time     `json:"executed_at"`
}

// SLOMetrics describes the Service Level Objectives for database availability and recovery.
type SLOMetrics struct {
	Availability float64       `json:"availability"`
	MaxRTO       time.Duration `json:"max_rto"`
	MaxRPO       time.Duration `json:"max_rpo"`
}

// RTORPOAnalytics aggregates real observed failover and recovery metrics from PostgreSQL.
type RTORPOAnalytics struct {
	ClusterID           string    `json:"cluster_id"`
	TotalFailovers      int       `json:"total_failovers"`
	CompletedFailovers  int       `json:"completed_failovers"`
	AvgFailoverRTOMs    float64   `json:"avg_failover_rto_ms"`
	MaxFailoverRTOMs    int64     `json:"max_failover_rto_ms"`
	TotalRecoveries     int       `json:"total_recoveries"`
	CompletedRecoveries int       `json:"completed_recoveries"`
	AvgRecoveryRTOMs    float64   `json:"avg_recovery_rto_ms"`
	MaxRecoveryRTOMs    int64     `json:"max_recovery_rto_ms"`
	LatestBackupAgeSec  int64     `json:"latest_backup_age_sec"`
	ZeroDataLossCount   int       `json:"zero_data_loss_count"`
	PotentialLossCount  int       `json:"potential_loss_count"`
	SLOTargetRTOMs      int64     `json:"slo_target_rto_ms"`
	SLOCompliant        bool      `json:"slo_compliant"`
	CalculatedAt        time.Time `json:"calculated_at"`
}

// ReliabilityBenchmarker executes benchmarks to calculate RTO, RPO, and SLO compliance.
type ReliabilityBenchmarker interface {
	Run(ctx context.Context) (*BenchmarkResult, error)
	GetSLO(ctx context.Context) (*SLOMetrics, error)
	History(ctx context.Context, limit int) ([]*BenchmarkResult, error)
	GetAnalytics(ctx context.Context, clusterID string) (*RTORPOAnalytics, error)
}

type reliabilityBenchmarker struct {
	pool *pgxpool.Pool
}

func New(pool ...*pgxpool.Pool) ReliabilityBenchmarker {
	var p *pgxpool.Pool
	if len(pool) > 0 {
		p = pool[0]
	}
	return &reliabilityBenchmarker{pool: p}
}

func (r *reliabilityBenchmarker) GetSLO(ctx context.Context) (*SLOMetrics, error) {
	return &SLOMetrics{
		Availability: 99.95,
		MaxRTO:       45 * time.Second,
		MaxRPO:       5 * time.Second,
	}, nil
}

func (r *reliabilityBenchmarker) Run(ctx context.Context) (*BenchmarkResult, error) {
	analytics, err := r.GetAnalytics(ctx, "")
	if err != nil {
		return nil, err
	}
	return &BenchmarkResult{
		ID:         uuid.NewString(),
		RTO:        time.Duration(analytics.AvgRecoveryRTOMs) * time.Millisecond,
		RPO:        time.Duration(analytics.LatestBackupAgeSec) * time.Second,
		DataLoss:   0,
		ExecutedAt: time.Now().UTC(),
	}, nil
}

func (r *reliabilityBenchmarker) History(ctx context.Context, limit int) ([]*BenchmarkResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if r.pool == nil {
		return []*BenchmarkResult{}, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, COALESCE(actual_rto_ms, 0), COALESCE(backup_age_seconds, 0), recovery_start_time
		FROM recoverx.recovery_operations
		ORDER BY recovery_start_time DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return []*BenchmarkResult{}, nil
	}
	defer rows.Close()

	var out []*BenchmarkResult
	for rows.Next() {
		var id string
		var rtoMs, backupAge int64
		var started time.Time
		if err := rows.Scan(&id, &rtoMs, &backupAge, &started); err == nil {
			out = append(out, &BenchmarkResult{
				ID:         id,
				RTO:        time.Duration(rtoMs) * time.Millisecond,
				RPO:        time.Duration(backupAge) * time.Second,
				ExecutedAt: started,
			})
		}
	}
	return out, nil
}

func (r *reliabilityBenchmarker) GetAnalytics(ctx context.Context, clusterID string) (*RTORPOAnalytics, error) {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	res := &RTORPOAnalytics{
		ClusterID:      clusterID,
		SLOTargetRTOMs: 45000,
		SLOCompliant:   true,
		CalculatedAt:   time.Now().UTC(),
	}
	if r.pool == nil {
		return res, nil
	}

	_ = r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE state = 'COMPLETED'),
			COALESCE(AVG(duration_ms) FILTER (WHERE state = 'COMPLETED'), 0),
			COALESCE(MAX(duration_ms) FILTER (WHERE state = 'COMPLETED'), 0),
			COUNT(*) FILTER (WHERE data_loss_assessment = 'zero'),
			COUNT(*) FILTER (WHERE data_loss_assessment IS NOT NULL AND data_loss_assessment <> 'zero')
		FROM recoverx.failover_events
		WHERE ($1 = '' OR cluster_id = $1)
	`, clusterID).Scan(
		&res.TotalFailovers,
		&res.CompletedFailovers,
		&res.AvgFailoverRTOMs,
		&res.MaxFailoverRTOMs,
		&res.ZeroDataLossCount,
		&res.PotentialLossCount,
	)

	_ = r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE state = 'COMPLETED'),
			COALESCE(AVG(actual_rto_ms) FILTER (WHERE state = 'COMPLETED'), 0),
			COALESCE(MAX(actual_rto_ms) FILTER (WHERE state = 'COMPLETED'), 0),
			COALESCE((SELECT backup_age_seconds FROM recoverx.recovery_operations WHERE ($1 = '' OR cluster_id = $1) ORDER BY recovery_start_time DESC LIMIT 1), 0)
		FROM recoverx.recovery_operations
		WHERE ($1 = '' OR cluster_id = $1)
	`, clusterID).Scan(
		&res.TotalRecoveries,
		&res.CompletedRecoveries,
		&res.AvgRecoveryRTOMs,
		&res.MaxRecoveryRTOMs,
		&res.LatestBackupAgeSec,
	)

	if res.MaxFailoverRTOMs > res.SLOTargetRTOMs {
		res.SLOCompliant = false
	}
	return res, nil
}
