import { useCallback, useEffect, useState } from 'react';
import { Clock, History, RotateCcw, ShieldAlert } from 'lucide-react';
import { extractApiError, recoveryApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { ManagedCluster, RecoveryOperation, RecoveryPointsResponse } from '../types';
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

function toLocalInputValue(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function PITRPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId, hasMinRole } = useAuth();
  const canOperate = hasMinRole('OPERATOR');

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [points, setPoints] = useState<RecoveryPointsResponse | null>(null);
  const [operations, setOperations] = useState<RecoveryOperation[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [targetTime, setTargetTime] = useState('');
  const [isolated, setIsolated] = useState(true);
  const [targetContainer, setTargetContainer] = useState('');
  const [validationError, setValidationError] = useState<string | null>(null);

  const [confirmOpen, setConfirmOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [actionMsg, setActionMsg] = useState<string | null>(null);

  useEffect(() => {
    let mounted = true;
    saasApi
      .listManagedClusters(activeOrgId || undefined)
      .then((cls) => {
        if (!mounted) return;
        setClusters(cls);
        if (!clusterId && cls.length > 0) {
          setClusterId(cls[0].id);
          setActiveClusterId(cls[0].id);
        }
      })
      .catch(() => {});
    return () => {
      mounted = false;
    };
  }, [activeOrgId, clusterId, setActiveClusterId]);

  const load = useCallback(async () => {
    if (!clusterId) {
      setLoading(false);
      return;
    }
    try {
      const [pts, ops] = await Promise.all([
        recoveryApi.getRecoveryPoints(clusterId),
        recoveryApi.listRecoveries(clusterId),
      ]);
      setPoints(pts);
      setOperations(ops);
      setError(null);
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setLoading(false);
    }
  }, [clusterId]);

  useEffect(() => {
    setLoading(true);
    void load();
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [load]);

  const validateAndOpenConfirm = () => {
    setValidationError(null);
    if (!clusterId) {
      setValidationError('Please select a cluster.');
      return;
    }
    if (!targetTime) {
      setValidationError('Target recovery timestamp is required.');
      return;
    }
    const targetDate = new Date(targetTime);
    if (Number.isNaN(targetDate.getTime())) {
      setValidationError('Invalid target timestamp format.');
      return;
    }
    if (points?.earliest_recoverable) {
      const earliest = new Date(points.earliest_recoverable);
      if (!Number.isNaN(earliest.getTime()) && targetDate < earliest) {
        setValidationError(`Target time must not be earlier than ${earliest.toLocaleString()}.`);
        return;
      }
    }
    if (points?.latest_recoverable) {
      const latest = new Date(points.latest_recoverable);
      if (!Number.isNaN(latest.getTime()) && targetDate > latest) {
        setValidationError(`Target time must not be later than ${latest.toLocaleString()}.`);
        return;
      }
    }
    setConfirmOpen(true);
  };

  const handleTriggerPITR = async (reason: string) => {
    if (!clusterId || !targetTime) return;
    setSubmitting(true);
    setActionMsg(null);
    try {
      const iso = new Date(targetTime).toISOString();
      await recoveryApi.triggerPITR(clusterId, {
        target_time: iso,
        isolated,
        target_container: targetContainer.trim() || undefined,
        approve_production_replace: !isolated,
        reason,
      });
      setConfirmOpen(false);
      setActionMsg(`PITR restore queued for ${new Date(iso).toLocaleString()} (${isolated ? 'isolated' : 'production replace'}).`);
      await load();
    } catch (err) {
      setError(extractApiError(err));
      setConfirmOpen(false);
    } finally {
      setSubmitting(false);
    }
  };

  const pitrOps = operations.filter((op) => op.operation_type?.toLowerCase().includes('pitr') || op.target_timestamp);

  const columns: Column<RecoveryOperation>[] = [
    {
      key: 'id',
      header: 'Operation ID',
      render: (op) => <code className="mono">{op.id.slice(0, 8)}…</code>,
    },
    {
      key: 'type',
      header: 'Type',
      render: (op) => op.operation_type,
    },
    {
      key: 'state',
      header: 'State',
      render: (op) => <StatusBadge status={op.state} />,
    },
    {
      key: 'target_timestamp',
      header: 'Target Time',
      render: (op) => (op.target_timestamp ? new Date(op.target_timestamp).toLocaleString() : '—'),
    },
    {
      key: 'isolated',
      header: 'Mode',
      render: (op) => (
        <StatusBadge
          status={op.isolated_target === false ? 'warning' : 'info'}
          label={op.isolated_target === false ? 'Production Replace' : 'Isolated'}
        />
      ),
    },
    {
      key: 'current_stage',
      header: 'Stage',
      render: (op) => op.current_stage || '—',
    },
    {
      key: 'started_at',
      header: 'Started',
      render: (op) => (op.started_at ? new Date(op.started_at).toLocaleString() : '—'),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Point-in-Time Recovery (PITR)"
        subtitle="Restore PostgreSQL state to a verified timestamp within the WAL archive window."
        actions={
          <select
            className="select"
            aria-label="Select cluster"
            value={clusterId}
            onChange={(e) => {
              setClusterId(e.target.value);
              setActiveClusterId(e.target.value);
            }}
          >
            <option value="">— Select cluster —</option>
            {clusters.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name} ({c.environment})
              </option>
            ))}
          </select>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}
      {actionMsg && (
        <div className="banner banner-info" role="status">
          <span>{actionMsg}</span>
        </div>
      )}

      <div className="grid grid-3">
        <StatCard
          label="Earliest Recoverable"
          value={points?.earliest_recoverable ? new Date(points.earliest_recoverable).toLocaleString() : '—'}
          icon={<History size={18} />}
        />
        <StatCard
          label="Latest Recoverable"
          value={points?.latest_recoverable ? new Date(points.latest_recoverable).toLocaleString() : '—'}
          tone="success"
          icon={<Clock size={18} />}
        />
        <StatCard
          label="WAL Archive Valid"
          value={points?.wal_archive_range?.valid ? 'Yes' : points ? 'Unknown / No' : '—'}
          tone={points?.wal_archive_range?.valid ? 'success' : 'warning'}
          icon={<RotateCcw size={18} />}
        />
      </div>

      {canOperate && (
        <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="card-header">
            <h3 className="card-title">Trigger Point-in-Time Restore</h3>
          </div>

          {validationError && <ErrorBanner message={validationError} />}

          <div className="grid grid-2">
            <div className="field">
              <label className="field-label">Target Timestamp (local time)</label>
              <input
                type="datetime-local"
                step="1"
                className="input"
                value={targetTime}
                min={toLocalInputValue(points?.earliest_recoverable)}
                max={toLocalInputValue(points?.latest_recoverable)}
                onChange={(e) => setTargetTime(e.target.value)}
              />
            </div>

            <div className="field">
              <label className="field-label">Target Container (optional, for isolated restore)</label>
              <input
                type="text"
                className="input"
                placeholder="e.g. recoverx-pitr-sandbox"
                value={targetContainer}
                onChange={(e) => setTargetContainer(e.target.value)}
                disabled={!isolated}
              />
            </div>
          </div>

          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input
              type="checkbox"
              checked={isolated}
              onChange={(e) => setIsolated(e.target.checked)}
            />
            <span>Isolated restore (recommended — restores into an isolated target without replacing production primary)</span>
          </label>

          {!isolated && (
            <div className="banner banner-error">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <ShieldAlert size={16} />
                <span>
                  Production replace mode is enabled. This will overwrite live cluster data and requires typing{' '}
                  <code className="mono">REPLACE PRODUCTION</code> to confirm.
                </span>
              </div>
            </div>
          )}

          <div>
            <button type="button" className="btn btn-primary" onClick={validateAndOpenConfirm}>
              <RotateCcw size={15} /> Start PITR Restore
            </button>
          </div>
        </div>
      )}

      {loading ? (
        <LoadingSkeleton rows={4} />
      ) : pitrOps.length === 0 ? (
        <EmptyState
          title="No PITR Operations"
          description="No point-in-time recovery operations have been executed for this cluster."
        />
      ) : (
        <div className="card">
          <div className="card-header">
            <h3 className="card-title">PITR Restore Progress &amp; History</h3>
          </div>
          <DataTable<RecoveryOperation>
            rows={pitrOps}
            columns={columns}
            rowKey={(op) => op.id}
            searchFilter={(op, q) =>
              [op.id, op.state, op.operation_type, op.current_stage].some((v) => v?.toLowerCase().includes(q))
            }
          />
        </div>
      )}

      <ConfirmDialog
        open={confirmOpen}
        title={isolated ? 'Confirm Isolated PITR Restore' : 'Confirm Production Replace PITR'}
        description={
          isolated
            ? `Restore cluster to ${targetTime ? new Date(targetTime).toLocaleString() : ''} in an isolated environment.`
            : `DANGER: You are about to replace the production cluster data with state from ${targetTime ? new Date(targetTime).toLocaleString() : ''}. Type REPLACE PRODUCTION to proceed.`
        }
        requireReason
        requireTypedText={isolated ? undefined : 'REPLACE PRODUCTION'}
        confirmLabel={isolated ? 'Start Isolated PITR' : 'Replace Production'}
        danger={!isolated}
        busy={submitting}
        onConfirm={(reason) => void handleTriggerPITR(reason)}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
}

export default PITRPage;
