package pitr

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/recoverx/recoverx/internal/backup"
)

type mockBackupMgr struct {
	backups   []*backup.BackupMetadata
	integrity *backup.IntegrityReport
	archive   *backup.ArchiveStatus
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
	return m.integrity, nil
}
func (m *mockBackupMgr) GetArchiveStatus(ctx context.Context) (*backup.ArchiveStatus, error) {
	return m.archive, nil
}

func TestValidateTarget_RejectsInvalidTimestampsAndMissingWAL(t *testing.T) {
	now := time.Now().UTC()
	bkTime := now.Add(-1 * time.Hour)

	mgr := NewManager(nil, &mockBackupMgr{
		backups: []*backup.BackupMetadata{
			{ID: "20261126-100000F", Type: backup.BackupFull, Status: "completed", Verified: true, CompletedAt: bkTime},
		},
		integrity: &backup.IntegrityReport{Healthy: true, MinArchivedWAL: "000000010000000100000070", MaxArchivedWAL: "000000010000000100000080"},
		archive:   &backup.ArchiveStatus{Healthy: true, LastArchivedTime: now.Add(-1 * time.Minute)},
	}, nil, nil)

	// 1. Future timestamp rejected
	future := now.Add(10 * time.Minute)
	if _, _, err := mgr.ValidateTarget(context.Background(), PITRRequest{TargetTime: &future}); !errors.Is(err, ErrTimestampInFuture) {
		t.Errorf("expected ErrTimestampInFuture, got %v", err)
	}

	// 2. Timestamp before earliest backup rejected
	tooEarly := bkTime.Add(-30 * time.Minute)
	if _, _, err := mgr.ValidateTarget(context.Background(), PITRRequest{TargetTime: &tooEarly}); !errors.Is(err, ErrTimestampBeforeEarliest) {
		t.Errorf("expected ErrTimestampBeforeEarliest, got %v", err)
	}

	// 3. Overwrite production without explicit approval rejected
	validTarget := bkTime.Add(15 * time.Minute)
	if _, _, err := mgr.ValidateTarget(context.Background(), PITRRequest{TargetTime: &validTarget, OverwriteProduction: true}); !errors.Is(err, ErrProductionOverwriteForbidden) {
		t.Errorf("expected ErrProductionOverwriteForbidden, got %v", err)
	}

	// 4. Valid target accepted
	_, chosen, err := mgr.ValidateTarget(context.Background(), PITRRequest{TargetTime: &validTarget})
	if err != nil || chosen == nil || chosen.ID != "20261126-100000F" {
		t.Errorf("expected valid target to choose 20261126-100000F, got err=%v chosen=%v", err, chosen)
	}

	// 5. Missing WAL archive rejected when target > backup stop time
	mgrNoWAL := NewManager(nil, &mockBackupMgr{
		backups: []*backup.BackupMetadata{
			{ID: "20261126-100000F", Type: backup.BackupFull, Status: "completed", Verified: true, CompletedAt: bkTime},
		},
		integrity: &backup.IntegrityReport{Healthy: false, MinArchivedWAL: "", MaxArchivedWAL: ""},
		archive:   &backup.ArchiveStatus{Healthy: false},
	}, nil, nil)
	if _, _, err := mgrNoWAL.ValidateTarget(context.Background(), PITRRequest{TargetTime: &validTarget}); !errors.Is(err, ErrMissingWALArchive) {
		t.Errorf("expected ErrMissingWALArchive, got %v", err)
	}
}
