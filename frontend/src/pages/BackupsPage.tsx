import { useCallback, useEffect, useState } from 'react';
import { Archive, CheckCircle2, Database, HardDrive, Play, ShieldCheck } from 'lucide-react';
import { extractApiError, recoveryApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { BackupRecord } from '../types';
import {
  ConfirmDialog,
  DataTable,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { Column } from '../components/ui';

function formatBytes(bytes?: number): string {
  if (bytes == null || Number.isNaN(bytes)) return '—';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let val = bytes / 1024;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  return `${val.toFixed(1)} ${units[idx]}`;
}

export function BackupsPage() {
  const { hasMinRole } = useAuth();
  const canOperate = hasMinRole('OPERATOR');

  const [backups, setBackups] = useState<BackupRecord[]>([]);
  const [archiveStatus, setArchiveStatus] = useState<Record<string, unknown> | null>(null);
  const [integrity, setIntegrity] = useState<Record<string, unknown> | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<BackupRecord | null>(null);

  const [backupType, setBackupType] = useState<'full' | 'diff' | 'incr'>('full');
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [triggering, setTriggering] = useState(false);
  const [actionMsg, setActionMsg] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [list, arch, integ] = await Promise.all([
        recoveryApi.listBackups(),
        recoveryApi.getArchiveStatus().catch(() => null),
        recoveryApi.getBackupIntegrity().catch(() => null),
      ]);
      setBackups(list);
      setArchiveStatus(arch);
      setIntegrity(integ);
      setError(null);
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 10000);
    return () => clearInterval(id);
  }, [load]);

  const handleTriggerBackup = async () => {
    setTriggering(true);
    setActionMsg(null);
    try {
      await recoveryApi.triggerBackup(backupType);
      setConfirmOpen(false);
      setActionMsg(`Triggered ${backupType.toUpperCase()} backup.`);
      await load();
    } catch (err) {
      setError(extractApiError(err));
      setConfirmOpen(false);
    } finally {
      setTriggering(false);
    }
  };

  const verifiedCount = backups.filter(
    (b) => b.verified || b.verification_status === 'verified' || b.status === 'completed',
  ).length;
  const totalBytes = backups.reduce((acc, b) => acc + (b.size_bytes ?? b.repo_size_bytes ?? 0), 0);
  const archiveOk = archiveStatus
    ? String(archiveStatus.status ?? archiveStatus.archive_status ?? 'unknown')
    : 'unknown';

  const columns: Column<BackupRecord>[] = [
    {
      key: 'id',
      header: 'Backup ID / Label',
      render: (b) => <code className="mono">{b.label || b.id}</code>,
    },
    {
      key: 'type',
      header: 'Type',
      render: (b) => <StatusBadge status={b.type} label={b.type?.toUpperCase() || 'FULL'} />,
    },
    {
      key: 'status',
      header: 'Status',
      render: (b) => <StatusBadge status={b.status} />,
    },
    {
      key: 'verified',
      header: 'Verification',
      render: (b) => (
        <StatusBadge
          status={b.verified ? 'verified' : b.verification_status || 'pending'}
          label={b.verified ? 'verified' : b.verification_status || 'unverified'}
        />
      ),
    },
    {
      key: 'size',
      header: 'Size',
      render: (b) => formatBytes(b.size_bytes ?? b.repo_size_bytes),
    },
    {
      key: 'started_at',
      header: 'Started',
      render: (b) => (b.started_at ? new Date(b.started_at).toLocaleString() : '—'),
    },
    {
      key: 'completed_at',
      header: 'Completed',
      render: (b) => (b.completed_at ? new Date(b.completed_at).toLocaleString() : '—'),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Backup Management"
        subtitle="pgBackRest physical backups, verification status, and WAL archive health."
        actions={
          canOperate ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <select
                className="select"
                aria-label="Backup type"
                value={backupType}
                onChange={(e) => setBackupType(e.target.value as 'full' | 'diff' | 'incr')}
              >
                <option value="full">Full Backup</option>
                <option value="diff">Differential Backup</option>
                <option value="incr">Incremental Backup</option>
              </select>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => setConfirmOpen(true)}
              >
                <Play size={15} /> Trigger Backup
              </button>
            </div>
          ) : undefined
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}
      {actionMsg && (
        <div className="banner banner-info" role="status">
          <span>{actionMsg}</span>
        </div>
      )}

      <div className="grid grid-4">
        <StatCard label="Total Backups" value={backups.length} icon={<Database size={18} />} />
        <StatCard
          label="Completed / Verified"
          value={verifiedCount}
          tone="success"
          icon={<CheckCircle2 size={18} />}
        />
        <StatCard label="Total Repo Size" value={formatBytes(totalBytes)} icon={<HardDrive size={18} />} />
        <StatCard
          label="WAL Archive Status"
          value={archiveOk}
          tone={archiveOk === 'ok' || archiveOk === 'healthy' || archiveOk === 'active' ? 'success' : 'info'}
          icon={<Archive size={18} />}
        />
      </div>

      {(archiveStatus || integrity) && (
        <div className="grid grid-2">
          {archiveStatus && (
            <div className="card">
              <div className="card-header">
                <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <Archive size={16} /> WAL Archive Status
                </h3>
                <StatusBadge status={archiveOk} />
              </div>
              <pre
                className="mono"
                style={{
                  fontSize: 12,
                  color: 'var(--text-secondary)',
                  margin: 0,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                }}
              >
                {JSON.stringify(archiveStatus, null, 2)}
              </pre>
            </div>
          )}

          {integrity && (
            <div className="card">
              <div className="card-header">
                <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <ShieldCheck size={16} /> Backup Integrity
                </h3>
              </div>
              <pre
                className="mono"
                style={{
                  fontSize: 12,
                  color: 'var(--text-secondary)',
                  margin: 0,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                }}
              >
                {JSON.stringify(integrity, null, 2)}
              </pre>
            </div>
          )}
        </div>
      )}

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : backups.length === 0 ? (
        <EmptyState
          title="No Backups Recorded"
          description="No pgBackRest backups have been recorded yet."
        />
      ) : (
        <div className="card">
          <DataTable<BackupRecord>
            rows={backups}
            columns={columns}
            rowKey={(b) => b.id}
            searchPlaceholder="Filter backups by ID, label, type, or status..."
            searchFilter={(b, q) =>
              [b.id, b.label, b.type, b.status, b.stanza].some((v) => v?.toLowerCase().includes(q))
            }
            onRowClick={(b) => setSelected(b)}
          />
        </div>
      )}

      {selected && (
        <div className="modal-backdrop" onClick={() => setSelected(null)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h3 className="modal-title">Backup Detail</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>
                ✕
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
              <div><strong>ID:</strong> <code className="mono">{selected.id}</code></div>
              <div><strong>Label:</strong> <code className="mono">{selected.label || '—'}</code></div>
              <div><strong>Stanza:</strong> {selected.stanza || '—'}</div>
              <div><strong>Type:</strong> {selected.type}</div>
              <div><strong>Status:</strong> <StatusBadge status={selected.status} /></div>
              <div><strong>WAL Start / Stop:</strong> <code className="mono">{selected.wal_start || '—'} → {selected.wal_stop || '—'}</code></div>
              <div><strong>LSN Start / Stop:</strong> <code className="mono">{selected.lsn_start || '—'} → {selected.lsn_stop || '—'}</code></div>
              <div><strong>Size:</strong> {formatBytes(selected.size_bytes ?? selected.repo_size_bytes)}</div>
              <div><strong>Started:</strong> {selected.started_at ? new Date(selected.started_at).toLocaleString() : '—'}</div>
              <div><strong>Completed:</strong> {selected.completed_at ? new Date(selected.completed_at).toLocaleString() : '—'}</div>
              {selected.error && (
                <div style={{ color: 'var(--error)' }}><strong>Error:</strong> {selected.error}</div>
              )}
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={confirmOpen}
        title={`Trigger ${backupType.toUpperCase()} Backup`}
        description={`Start a ${backupType} pgBackRest backup on the active cluster?`}
        confirmLabel="Start Backup"
        danger={false}
        busy={triggering}
        onConfirm={() => void handleTriggerBackup()}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
}

export default BackupsPage;
