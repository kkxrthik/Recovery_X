package backup_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apibackup "github.com/recoverx/recoverx/internal/api/backup"
	"github.com/recoverx/recoverx/internal/backup"
)

type mockBackupManager struct {
	backups   []*backup.BackupMetadata
	created   *backup.BackupMetadata
	integrity *backup.IntegrityReport
	archive   *backup.ArchiveStatus
	err       error
}

func (m *mockBackupManager) CreateBackup(ctx context.Context, bType backup.BackupType) (*backup.BackupMetadata, error) {
	return m.created, m.err
}

func (m *mockBackupManager) ListBackups(ctx context.Context) ([]*backup.BackupMetadata, error) {
	return m.backups, m.err
}

func (m *mockBackupManager) RestoreBackup(ctx context.Context, backupID string, targetDir string) error {
	return m.err
}

func (m *mockBackupManager) VerifyIntegrity(ctx context.Context) (*backup.IntegrityReport, error) {
	return m.integrity, m.err
}

func (m *mockBackupManager) GetArchiveStatus(ctx context.Context) (*backup.ArchiveStatus, error) {
	return m.archive, m.err
}

func TestBackupHandler_List(t *testing.T) {
	mockMgr := &mockBackupManager{
		backups: []*backup.BackupMetadata{
			{
				ID:          "20261109-120000F",
				Type:        backup.BackupFull,
				Status:      "completed",
				Size:        45000000,
				StartLSN:    "0/3000028",
				StopLSN:     "0/3000100",
				CreatedAt:   time.Now().Add(-2 * time.Hour),
				CompletedAt: time.Now().Add(-1*time.Hour - 58*time.Minute),
				DurationSec: 120,
				StoragePath: "/var/lib/pgbackrest/backup/recoverx/20261109-120000F",
				Verified:    true,
			},
		},
	}

	h := apibackup.NewHandler(mockMgr)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/backup/list", nil)
	rr := httptest.NewRecorder()

	h.List(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp struct {
		Backups []*backup.BackupMetadata `json:"backups"`
		Count   int                      `json:"count"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Count != 1 {
		t.Errorf("expected 1 backup, got %d", resp.Count)
	}
	if resp.Backups[0].ID != "20261109-120000F" {
		t.Errorf("unexpected backup ID: %s", resp.Backups[0].ID)
	}
}

func TestBackupHandler_Create(t *testing.T) {
	mockMgr := &mockBackupManager{
		created: &backup.BackupMetadata{
			ID:          "20261109-150000I",
			Type:        backup.BackupIncr,
			Status:      "completed",
			Size:        1500000,
			Verified:    true,
			StoragePath: "/var/lib/pgbackrest/backup/recoverx/20261109-150000I",
		},
	}

	h := apibackup.NewHandler(mockMgr)

	reqBody := []byte(`{"type":"incr"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/backup/create", bytes.NewReader(reqBody))
	rr := httptest.NewRecorder()

	h.Create(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d", rr.Code)
	}

	var meta backup.BackupMetadata
	if err := json.NewDecoder(rr.Body).Decode(&meta); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if meta.Type != backup.BackupIncr {
		t.Errorf("expected incr backup, got %s", meta.Type)
	}
}

func TestBackupHandler_Integrity(t *testing.T) {
	mockMgr := &mockBackupManager{
		integrity: &backup.IntegrityReport{
			Stanza:         "recoverx",
			Healthy:        true,
			Message:        "Stanza check passed",
			TotalBackups:   3,
			LatestBackup:   "20261109-150000I",
			MinArchivedWAL: "000000010000000000000001",
			MaxArchivedWAL: "000000010000000000000009",
			CheckedAt:      time.Now().UTC(),
		},
	}

	h := apibackup.NewHandler(mockMgr)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/backup/integrity", nil)
	rr := httptest.NewRecorder()

	h.Integrity(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var rep backup.IntegrityReport
	if err := json.NewDecoder(rr.Body).Decode(&rep); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !rep.Healthy {
		t.Errorf("expected Healthy true, got false")
	}
}
