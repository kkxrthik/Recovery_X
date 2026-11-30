import { useCallback, useEffect, useState } from 'react';
import { Activity, CheckCircle2, Play, RefreshCw, XCircle } from 'lucide-react';
import { extractApiError, recoveryApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { ManagedCluster, RecoveryOperation } from '../types';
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

export function RecoveryPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId, hasMinRole } = useAuth();
  const canOperate = hasMinRole('OPERATOR');

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [operations, setOperations] = useState<RecoveryOperation[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<RecoveryOperation | null>(null);

  const [showTrigger, setShowTrigger] = useState(false);
  const [operationType, setOperationType] = useState('node_recovery');
  const [targetNodeId, setTargetNodeId] = useState('');
  const [forceBaseBackup, setForceBaseBackup] = useState(false);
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
    try {
      const ops = await recoveryApi.listRecoveries(clusterId || undefined);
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

  const handleTrigger = async (reason: string) => {
    if (!clusterId) return;
    setSubmitting(true);
    setActionMsg(null);
    try {
      await recoveryApi.triggerRecovery(clusterId, {
        operation_type: operationType,
        target_node_id: targetNodeId.trim() || undefined,
        force_base_backup: forceBaseBackup,
        reason,
      });
      setConfirmOpen(false);
      setShowTrigger(false);
      setTargetNodeId('');
      setActionMsg(`Triggered ${operationType} recovery workflow.`);
      await load();
    } catch (err) {
      setError(extractApiError(err));
      setConfirmOpen(false);
    } finally {
      setSubmitting(false);
    }
  };

  const completed = operations.filter((o) => o.state === 'completed').length;
  const failed = operations.filter((o) => o.state === 'failed').length;
  const active = operations.filter((o) =>
    ['pending', 'running', 'in_progress', 'restore_in_progress', 'wal_replay_in_progress', 'validating'].includes(o.state),
  ).length;

  const columns: Column<RecoveryOperation>[] = [
    {
      key: 'id',
      header: 'ID',
      render: (op) => <code className="mono">{op.id.slice(0, 8)}…</code>,
    },
    {
      key: 'operation_type',
      header: 'Operation',
      render: (op) => <StatusBadge status="info" label={op.operation_type} />,
    },
    {
      key: 'state',
      header: 'State',
      render: (op) => <StatusBadge status={op.state} />,
    },
    {
      key: 'current_stage',
      header: 'Current Stage',
      render: (op) => op.current_stage || '—',
    },
    {
      key: 'target_node_id',
      header: 'Target Node',
      render: (op) => (op.target_node_id ? <code className="mono">{op.target_node_id}</code> : '—'),
    },
    {
      key: 'rto_ms',
      header: 'RTO (ms)',
      render: (op) => (op.rto_ms != null ? op.rto_ms.toLocaleString() : '—'),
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
        title="Recovery Orchestration"
        subtitle="Automated recovery state machines, stage pipelines, and workflow history."
        actions={
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <select
              className="select"
              aria-label="Filter by cluster"
              value={clusterId}
              onChange={(e) => {
                setClusterId(e.target.value);
                setActiveClusterId(e.target.value);
              }}
            >
              <option value="">All Clusters</option>
              {clusters.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} ({c.environment})
                </option>
              ))}
            </select>
            {canOperate && clusterId && (
              <button type="button" className="btn btn-primary" onClick={() => setShowTrigger(true)}>
                <Play size={15} /> Trigger Recovery
              </button>
            )}
          </div>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}
      {actionMsg && (
        <div className="banner banner-info" role="status">
          <span>{actionMsg}</span>
        </div>
      )}

      <div className="grid grid-4">
        <StatCard label="Total Workflows" value={operations.length} icon={<Activity size={18} />} />
        <StatCard label="Active" value={active} tone="info" icon={<RefreshCw size={18} />} />
        <StatCard label="Completed" value={completed} tone="success" icon={<CheckCircle2 size={18} />} />
        <StatCard label="Failed" value={failed} tone="error" icon={<XCircle size={18} />} />
      </div>

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : operations.length === 0 ? (
        <EmptyState
          title="No Recovery Workflows"
          description="No recovery operations have been triggered for this selection."
        />
      ) : (
        <div className="card">
          <DataTable<RecoveryOperation>
            rows={operations}
            columns={columns}
            rowKey={(op) => op.id}
            searchPlaceholder="Filter workflows by ID, operation, stage, or state..."
            searchFilter={(op, q) =>
              [op.id, op.operation_type, op.state, op.current_stage, op.target_node_id].some((v) =>
                v?.toLowerCase().includes(q),
              )
            }
            onRowClick={(op) => setSelected(op)}
          />
        </div>
      )}

      {selected && (
        <div className="modal-backdrop" onClick={() => setSelected(null)}>
          <div className="modal" style={{ maxWidth: 680 }} onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h3 className="modal-title">Recovery Workflow Detail</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>
                ✕
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12, fontSize: 13 }}>
              <div className="grid grid-2">
                <div><strong>ID:</strong> <code className="mono">{selected.id}</code></div>
                <div><strong>Type:</strong> {selected.operation_type}</div>
                <div><strong>State:</strong> <StatusBadge status={selected.state} /></div>
                <div><strong>Current Stage:</strong> {selected.current_stage || '—'}</div>
                <div><strong>Target Node:</strong> <code className="mono">{selected.target_node_id || '—'}</code></div>
                <div><strong>Requested By:</strong> {selected.requested_by || '—'}</div>
                <div><strong>RTO:</strong> {selected.rto_ms != null ? `${selected.rto_ms} ms` : '—'}</div>
                <div><strong>RPO:</strong> {selected.rpo_ms != null ? `${selected.rpo_ms} ms` : '—'}</div>
              </div>

              {selected.error_message && (
                <div className="banner banner-error">{selected.error_message}</div>
              )}

              <div>
                <strong>Stage Pipeline</strong>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 6 }}>
                  {(selected.completed_stages || []).map((st) => (
                    <StatusBadge key={`done-${st}`} status="completed" label={`✓ ${st}`} />
                  ))}
                  {selected.current_stage &&
                    !(selected.completed_stages || []).includes(selected.current_stage) &&
                    !(selected.failed_stages || []).includes(selected.current_stage) && (
                      <StatusBadge status="running" label={`● ${selected.current_stage}`} />
                    )}
                  {(selected.failed_stages || []).map((st) => (
                    <StatusBadge key={`fail-${st}`} status="failed" label={`✕ ${st}`} />
                  ))}
                </div>
              </div>

              {selected.timeline && selected.timeline.length > 0 && (
                <div>
                  <strong>Timeline</strong>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 8 }}>
                    {selected.timeline.map((item, idx) => (
                      <div
                        key={idx}
                        style={{
                          display: 'flex',
                          justifyContent: 'space-between',
                          gap: 12,
                          padding: '8px 10px',
                          borderRadius: 6,
                          background: 'var(--bg-elevated)',
                          border: '1px solid var(--border-subtle)',
                        }}
                      >
                        <div>
                          <div style={{ fontWeight: 600 }}>{item.stage}</div>
                          <div style={{ color: 'var(--text-secondary)', fontSize: 12 }}>{item.message}</div>
                        </div>
                        <div style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                          {item.state && <StatusBadge status={item.state} />}
                          <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 4 }}>
                            {item.timestamp ? new Date(item.timestamp).toLocaleString() : '—'}
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {showTrigger && canOperate && (
        <div className="modal-backdrop" onClick={() => setShowTrigger(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h3 className="modal-title">Trigger Recovery Workflow</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowTrigger(false)}>
                ✕
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div className="field">
                <label className="field-label">Operation Type</label>
                <select
                  className="select"
                  value={operationType}
                  onChange={(e) => setOperationType(e.target.value)}
                >
                  <option value="node_recovery">Node Recovery (pg_rewind / basebackup)</option>
                  <option value="replica_rebuild">Replica Rebuild</option>
                  <option value="cluster_restore">Cluster Restore</option>
                </select>
              </div>
              <div className="field">
                <label className="field-label">Target Node ID (optional)</label>
                <input
                  type="text"
                  className="input"
                  placeholder="e.g. postgres-replica1"
                  value={targetNodeId}
                  onChange={(e) => setTargetNodeId(e.target.value)}
                />
              </div>
              <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
                <input
                  type="checkbox"
                  checked={forceBaseBackup}
                  onChange={(e) => setForceBaseBackup(e.target.checked)}
                />
                <span>Force fresh base backup (skip pg_rewind)</span>
              </label>
            </div>
            <div className="modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setShowTrigger(false)}>
                Cancel
              </button>
              <button type="button" className="btn btn-primary" onClick={() => setConfirmOpen(true)}>
                Proceed to Confirm
              </button>
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={confirmOpen}
        title="Confirm Recovery Workflow"
        description={`Trigger "${operationType}" on cluster "${clusters.find((c) => c.id === clusterId)?.name || clusterId}"?`}
        requireReason
        confirmLabel="Start Recovery"
        danger
        busy={submitting}
        onConfirm={(reason) => void handleTrigger(reason)}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
}

export default RecoveryPage;
