package monitoring

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/recoverx/recoverx/internal/backup"
	"github.com/recoverx/recoverx/internal/wal"
)

func TestParseMemBytes(t *testing.T) {
	tests := []struct {
		input    string
		expected int64
	}{
		{"256MB", 256 * 1024 * 1024},
		{"4GB", 4 * 1024 * 1024 * 1024},
		{"64kB", 64 * 1024},
		{"1024", 1024},
		{"", 256 * 1024 * 1024}, // Fallback
		{"invalid", 256 * 1024 * 1024},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := parseMemBytes(tt.input, 256*1024*1024)
			if got != tt.expected {
				t.Errorf("parseMemBytes(%q) = %d, expected %d", tt.input, got, tt.expected)
			}
		})
	}
}

func TestEvaluateClusterHealth(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := NewEngine(nil, logger, nil, nil, nil, nil).(*engine)

	// Case 1: All healthy
	nodesHealthy := []*NodeMetrics{
		{
			NodeID:           "primary",
			Role:             "primary",
			IsAvailable:      true,
			ConnectionStatus: "connected",
			WALArchiving:     &wal.ArchiveCompleteness{Healthy: true},
		},
		{
			NodeID:           "replica1",
			Role:             "replica",
			IsAvailable:      true,
			ConnectionStatus: "connected",
			ReplicationState: "streaming",
			ReplayLagBytes:   1024,
		},
		{
			NodeID:           "replica2",
			Role:             "replica",
			IsAvailable:      true,
			ConnectionStatus: "connected",
			ReplicationState: "streaming",
			ReplayLagBytes:   2048,
		},
	}

	h := e.evaluateClusterHealth(nodesHealthy)
	if h.Status != "healthy" {
		t.Errorf("expected healthy cluster status, got %q", h.Status)
	}
	if h.HealthyNodes != 3 || h.TotalNodes != 3 {
		t.Errorf("expected 3/3 healthy nodes, got %d/%d", h.HealthyNodes, h.TotalNodes)
	}
	if !h.ReplicationHealthy {
		t.Errorf("expected replication to be healthy")
	}
	if h.MaxReplicationLagBytes != 2048 {
		t.Errorf("expected max lag 2048, got %d", h.MaxReplicationLagBytes)
	}

	// Case 2: One replica disconnected
	nodesDegraded := []*NodeMetrics{
		{
			NodeID:           "primary",
			Role:             "primary",
			IsAvailable:      true,
			ConnectionStatus: "connected",
		},
		{
			NodeID:           "replica1",
			Role:             "replica",
			IsAvailable:      false,
			ConnectionStatus: "disconnected",
			ErrorMessage:     "connection timeout",
		},
	}

	hDegraded := e.evaluateClusterHealth(nodesDegraded)
	if hDegraded.Status != "degraded" {
		t.Errorf("expected degraded cluster status, got %q", hDegraded.Status)
	}
	if len(hDegraded.ActiveAlerts) == 0 {
		t.Errorf("expected active alerts for disconnected replica")
	}

	// Case 3: All nodes down (Critical)
	nodesCritical := []*NodeMetrics{
		{
			NodeID:           "primary",
			IsAvailable:      false,
			ConnectionStatus: "disconnected",
		},
	}

	hCritical := e.evaluateClusterHealth(nodesCritical)
	if hCritical.Status != "critical" {
		t.Errorf("expected critical cluster status, got %q", hCritical.Status)
	}
}

func TestUnreachableNodeMetrics(t *testing.T) {
	e := &engine{opts: DefaultEngineOptions()}
	target := TargetNode{
		ID:   "replica1",
		Role: "replica",
		Host: "postgres-replica1",
		Port: 5432,
	}

	m := e.unreachableNodeMetrics(target, errors.New("timeout dialing host"))
	if m.IsAvailable {
		t.Errorf("expected unreachable node to have IsAvailable=false")
	}
	if m.ConnectionStatus != "disconnected" {
		t.Errorf("expected ConnectionStatus='disconnected', got %q", m.ConnectionStatus)
	}
	if m.ErrorMessage != "timeout dialing host" {
		t.Errorf("expected error message to match")
	}
}

// mockBackupMgr implements backup.BackupManager for testing.
type mockBackupMgr struct {
	backups []*backup.BackupMetadata
}

func (m *mockBackupMgr) CreateBackup(ctx context.Context, bType backup.BackupType) (*backup.BackupMetadata, error) {
	return nil, nil
}
func (m *mockBackupMgr) ListBackups(ctx context.Context) ([]*backup.BackupMetadata, error) {
	return m.backups, nil
}
func (m *mockBackupMgr) RestoreBackup(ctx context.Context, backupID string, targetDir string) error {
	return nil
}
func (m *mockBackupMgr) VerifyIntegrity(ctx context.Context) (*backup.IntegrityReport, error) {
	return nil, nil
}
func (m *mockBackupMgr) GetArchiveStatus(ctx context.Context) (*backup.ArchiveStatus, error) {
	return nil, nil
}

func TestGetBackupByID(t *testing.T) {
	mockBM := &mockBackupMgr{
		backups: []*backup.BackupMetadata{
			{ID: "backup-20261121-full", Type: backup.BackupFull, Status: "completed"},
			{ID: "backup-20261121-incr", Type: backup.BackupIncr, Status: "completed"},
		},
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := NewEngine(nil, logger, nil, mockBM, nil, nil)

	ctx := context.Background()

	// 1. Found
	b, err := e.GetBackupByID(ctx, "backup-20261121-full")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if b.ID != "backup-20261121-full" {
		t.Errorf("expected backup ID 'backup-20261121-full', got %q", b.ID)
	}

	// 2. Not found
	_, err = e.GetBackupByID(ctx, "nonexistent")
	if !errors.Is(err, ErrBackupNotFound) {
		t.Errorf("expected ErrBackupNotFound, got %v", err)
	}
}

func TestEngineLifecycle(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := DefaultEngineOptions()
	opts.PollInterval = 50 * time.Millisecond
	opts.ProbeTimeout = 20 * time.Millisecond

	e := NewEngine(nil, logger, nil, nil, nil, &opts)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := e.Start(ctx); err != nil {
		t.Fatalf("failed to start engine: %v", err)
	}

	// Test double start returns error
	if err := e.Start(ctx); err == nil {
		t.Errorf("expected error on double start, got nil")
	}

	time.Sleep(100 * time.Millisecond)

	overview, err := e.GetClusterOverview(ctx)
	if err != nil {
		t.Fatalf("failed to get overview: %v", err)
	}
	if overview.Name == "" {
		t.Errorf("expected cluster overview name to be set")
	}

	e.Stop()
}
