package backup_test

import (
	"context"
	"strings"
	"testing"

	"github.com/recoverx/recoverx/internal/backup"
)

type mockCommandRunner struct {
	outputs map[string][]byte
	errors  map[string]error
}

func (m *mockCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	for k, out := range m.outputs {
		if strings.Contains(key, k) {
			return out, m.errors[k]
		}
	}
	return []byte("ok"), nil
}

func TestBackupManager_ListBackups(t *testing.T) {
	pgbackrestJSON := `[
		{
			"archive": [
				{
					"database": {"id": 1},
					"id": "15-1",
					"max": "000000010000000000000009",
					"min": "000000010000000000000001"
				}
			],
			"backup": [
				{
					"backrest": {"format": 5, "version": "2.44"},
					"database": {"id": 1},
					"info": {"delta": 41943040, "size": 41943040},
					"label": "20261109-120000F",
					"lsn": {"start": "0/3000028", "stop": "0/3000100"},
					"timestamp": {"start": 1794236400, "stop": 1794236520},
					"type": "full"
				},
				{
					"backrest": {"format": 5, "version": "2.44"},
					"database": {"id": 1},
					"info": {"delta": 2097152, "size": 44040192},
					"label": "20261109-130000I",
					"lsn": {"start": "0/4000028", "stop": "0/4000080"},
					"timestamp": {"start": 1794240000, "stop": 1794240030},
					"type": "incr"
				}
			],
			"name": "recoverx",
			"status": {"code": 0, "message": "ok"}
		}
	]`

	runner := &mockCommandRunner{
		outputs: map[string][]byte{
			"info": []byte(pgbackrestJSON),
		},
		errors: map[string]error{},
	}

	mgr := backup.New(nil, "recoverx", runner)

	backups, err := mgr.ListBackups(context.Background())
	if err != nil {
		t.Fatalf("unexpected error listing backups: %v", err)
	}

	if len(backups) != 2 {
		t.Fatalf("expected 2 backups, got %d", len(backups))
	}

	b1 := backups[0]
	if b1.ID != "20261109-120000F" || b1.Type != backup.BackupFull {
		t.Errorf("unexpected backup 1: ID=%s, Type=%s", b1.ID, b1.Type)
	}
	if b1.StartLSN != "0/3000028" || b1.StopLSN != "0/3000100" {
		t.Errorf("unexpected LSNs: start=%s, stop=%s", b1.StartLSN, b1.StopLSN)
	}

	b2 := backups[1]
	if b2.ID != "20261109-130000I" || b2.Type != backup.BackupIncr {
		t.Errorf("unexpected backup 2: ID=%s, Type=%s", b2.ID, b2.Type)
	}
}

func TestBackupManager_VerifyIntegrity(t *testing.T) {
	runner := &mockCommandRunner{
		outputs: map[string][]byte{
			"check": []byte("check command completed successfully\n"),
			"info":  []byte(`[{"name":"recoverx","backup":[],"status":{"code":0,"message":"ok"}}]`),
		},
		errors: map[string]error{},
	}

	mgr := backup.New(nil, "recoverx", runner)

	report, err := mgr.VerifyIntegrity(context.Background())
	if err != nil {
		t.Fatalf("unexpected error during verify integrity: %v", err)
	}

	if !report.Healthy {
		t.Errorf("expected report to be healthy")
	}
}

func TestBackupManager_RestoreBackup(t *testing.T) {
	runner := &mockCommandRunner{
		outputs: map[string][]byte{
			"restore": []byte("restore completed successfully"),
		},
		errors: map[string]error{},
	}

	mgr := backup.New(nil, "recoverx", runner)

	err := mgr.RestoreBackup(context.Background(), "20261109-120000F", "/tmp/restore_test")
	if err != nil {
		t.Fatalf("unexpected restore error: %v", err)
	}
}
