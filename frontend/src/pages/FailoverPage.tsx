import { useState, useEffect, useCallback } from 'react';
import { failoverApi, saasApi } from '../api/client';
import { FailoverEvent, ManagedCluster } from '../types';
import { useAuth } from '../context/AuthContext';
import {
  PageHeader, StatCard, StatusBadge, ErrorBanner, LoadingSkeleton,
  DataTable, ConfirmDialog, EmptyState
} from '../components/ui';
import type { Column } from '../components/ui';
import { AlertTriangle, ArrowRightLeft, Clock, CheckCircle, XCircle } from 'lucide-react';

export default function FailoverPage() {
  const { hasMinRole, activeOrgId } = useAuth();
  const canOperate = hasMinRole('OPERATOR');

  const [events, setEvents] = useState<FailoverEvent[]>([]);
  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<FailoverEvent | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [clusterId, setClusterId] = useState('');
  const [reason, setReason] = useState('');
  const [targetNodeId, setTargetNodeId] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [showConfirm, setShowConfirm] = useState(false);

  const load = useCallback(async () => {
    try {
      const [evts, cls] = await Promise.all([
        failoverApi.listFailovers(),
        saasApi.listManagedClusters(activeOrgId || undefined),
      ]);
      setEvents(evts);
      setClusters(cls);
      setError(null);
    } catch (e: any) {
      setError(e?.response?.data?.error ?? e?.message ?? 'Failed to load failover data');
    } finally {
      setLoading(false);
    }
  }, [activeOrgId]);

  useEffect(() => {
    load();
    const id = setInterval(load, 5000);
    return () => clearInterval(id);
  }, [load]);

  async function handleFailover() {
    if (!clusterId || !reason) return;
    setSubmitting(true);
    setSubmitError(null);
    try {
      await failoverApi.triggerFailover(clusterId, {
        reason,
        target_node_id: targetNodeId || undefined,
        confirm: true,
      });
      setShowConfirm(false);
      setShowForm(false);
      setClusterId('');
      setReason('');
      setTargetNodeId('');
      void load();
    } catch (e: any) {
      setSubmitError(e?.response?.data?.error ?? e?.message ?? 'Failover request failed');
      setShowConfirm(false);
    } finally {
      setSubmitting(false);
    }
  }

  const summary = {
    total: events.length,
    successful: events.filter(e => e.state === 'completed').length,
    failed: events.filter(e => e.state === 'failed').length,
    inProgress: events.filter(e => ['triggered', 'running', 'in_progress'].includes(e.state ?? '')).length,
  };

  const clusterName = (id: string) => clusters.find(c => c.id === id)?.name ?? id?.slice(0, 8) ?? '—';

  const columns: Column<FailoverEvent>[] = [
    { key: 'id', header: 'ID', render: (row) => <code style={{ fontSize: '0.75rem' }}>{row.id?.slice(0, 8)}…</code> },
    { key: 'cluster_id', header: 'Cluster', render: (row) => <span>{clusterName(row.cluster_id)}</span> },
    { key: 'trigger_type', header: 'Type', render: (row) => <StatusBadge status={row.trigger_type} label={row.trigger_type ?? '—'} /> },
    { key: 'state', header: 'Status', render: (row) => <StatusBadge status={row.state} label={row.state ?? '—'} /> },
    { key: 'reason', header: 'Reason', render: (row) => (
      <span style={{ maxWidth: 200, display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{row.reason ?? '—'}</span>
    )},
    { key: 'started_at', header: 'Started', render: (row) => row.started_at ? new Date(row.started_at).toLocaleString() : '—' },
    { key: 'duration_ms', header: 'Duration (ms)', render: (row) => row.duration_ms != null ? row.duration_ms.toLocaleString() : '—' },
  ];

  return (
    <div className="page-content">
      <PageHeader
        title="Failover Management"
        subtitle="History of automatic and manual failover events"
        actions={canOperate ? (
          <button className="btn btn-primary" onClick={() => setShowForm(true)}>
            <ArrowRightLeft size={16} /> Trigger Manual Failover
          </button>
        ) : undefined}
      />

      {error && <ErrorBanner message={error} onRetry={load} />}

      <div className="stat-grid">
        <StatCard label="Total Events" value={summary.total} icon={<ArrowRightLeft size={20} />} />
        <StatCard label="Successful" value={summary.successful} icon={<CheckCircle size={20} />} tone="success" />
        <StatCard label="In Progress" value={summary.inProgress} icon={<Clock size={20} />} tone="warning" />
        <StatCard label="Failed" value={summary.failed} icon={<XCircle size={20} />} tone="error" />
      </div>

      {loading ? (
        <LoadingSkeleton rows={6} />
      ) : events.length === 0 ? (
        <EmptyState title="No Failover Events" description="No failover events have been recorded yet." />
      ) : (
        <div className="card">
          <DataTable<FailoverEvent>
            rows={events}
            columns={columns}
            rowKey={(row) => row.id}
            searchFilter={(row, q) =>
              [row.cluster_id, row.reason, row.trigger_type, row.state].some(v => v?.toLowerCase().includes(q))
            }
            onRowClick={(row) => setSelected(row)}
          />
        </div>
      )}

      {/* Detail panel */}
      {selected && (
        <div className="modal-backdrop" onClick={() => setSelected(null)}>
          <div className="modal" style={{ maxWidth: 640 }} onClick={e => e.stopPropagation()}>
            <div className="modal-header">
              <h3>Failover Event Detail</h3>
              <button className="btn btn-ghost" onClick={() => setSelected(null)}>✕</button>
            </div>
            <div className="modal-body">
              <table className="detail-table">
                <tbody>
                  <tr><td>ID</td><td><code>{selected.id}</code></td></tr>
                  <tr><td>Cluster</td><td>{clusterName(selected.cluster_id)}</td></tr>
                  <tr><td>Trigger Type</td><td><StatusBadge status={selected.trigger_type} label={selected.trigger_type ?? '—'} /></td></tr>
                  <tr><td>State</td><td><StatusBadge status={selected.state} label={selected.state ?? '—'} /></td></tr>
                  <tr><td>Reason</td><td>{selected.reason ?? '—'}</td></tr>
                  <tr><td>Old Primary</td><td><code>{selected.old_primary_id ?? '—'}</code></td></tr>
                  <tr><td>New Primary</td><td><code>{selected.new_primary_id ?? '—'}</code></td></tr>
                  <tr><td>Selected Replica</td><td><code>{selected.selected_replica_id ?? '—'}</code></td></tr>
                  <tr><td>Duration (ms)</td><td>{selected.duration_ms != null ? selected.duration_ms.toLocaleString() : '—'}</td></tr>
                  <tr><td>Data Loss (bytes)</td><td>{selected.data_loss_bytes != null ? selected.data_loss_bytes.toLocaleString() : '—'}</td></tr>
                  <tr><td>Data Loss Risk</td><td>{selected.data_loss_risk ?? '—'}</td></tr>
                  <tr><td>Error</td><td style={{ color: 'var(--error)' }}>{selected.error_message ?? '—'}</td></tr>
                  <tr><td>Started</td><td>{selected.started_at ? new Date(selected.started_at).toLocaleString() : '—'}</td></tr>
                  <tr><td>Completed</td><td>{selected.completed_at ? new Date(selected.completed_at).toLocaleString() : '—'}</td></tr>
                </tbody>
              </table>
              {selected.timeline && selected.timeline.length > 0 && (
                <>
                  <h4 style={{ marginTop: '1.5rem', marginBottom: '0.75rem' }}>Timeline</h4>
                  <div className="timeline">
                    {selected.timeline.map((s, i) => (
                      <div key={i} className={`timeline-item ${s.status}`}>
                        <div className="timeline-dot" />
                        <div className="timeline-content">
                          <span className="timeline-label">{s.stage}</span>
                          <span className="timeline-time">{s.timestamp ? new Date(s.timestamp).toLocaleString() : '—'}</span>
                          {s.message && <span className="timeline-message">{s.message}</span>}
                        </div>
                      </div>
                    ))}
                  </div>
                </>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Manual failover form */}
      {showForm && canOperate && (
        <div className="modal-backdrop" onClick={() => { setShowForm(false); setSubmitError(null); }}>
          <div className="modal" style={{ maxWidth: 520 }} onClick={e => e.stopPropagation()}>
            <div className="modal-header">
              <h3><AlertTriangle size={18} style={{ color: 'var(--warning)' }} /> Manual Failover</h3>
              <button className="btn btn-ghost" onClick={() => { setShowForm(false); setSubmitError(null); }}>✕</button>
            </div>
            <div className="modal-body">
              <p style={{ color: 'var(--warning)', marginBottom: '1rem', fontSize: '0.875rem' }}>
                ⚠️ Manual failover promotes a replica to primary. This may cause brief downtime and potential data loss if replication is lagging.
              </p>
              {submitError && <ErrorBanner message={submitError} />}
              <div className="field">
                <label className="field-label">Cluster *</label>
                <select className="input" value={clusterId} onChange={e => setClusterId(e.target.value)}>
                  <option value="">— Select cluster —</option>
                  {clusters.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
                </select>
              </div>
              <div className="field">
                <label className="field-label">Reason *</label>
                <textarea className="input" rows={3} value={reason} onChange={e => setReason(e.target.value)} placeholder="Describe why you are triggering this failover..." />
              </div>
              <div className="field">
                <label className="field-label">Target Replica Node ID (optional)</label>
                <input className="input" type="text" value={targetNodeId} onChange={e => setTargetNodeId(e.target.value)} placeholder="Leave blank for automatic selection" />
              </div>
            </div>
            <div className="modal-footer">
              <button className="btn btn-secondary" onClick={() => { setShowForm(false); setSubmitError(null); }}>Cancel</button>
              <button className="btn btn-danger" disabled={!clusterId || !reason} onClick={() => setShowConfirm(true)}>
                Proceed to Confirm
              </button>
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={showConfirm}
        title="Confirm Manual Failover"
        description={`You are about to trigger a manual failover for cluster "${clusterName(clusterId)}". This may cause brief downtime. Type FAILOVER to confirm.`}
        requireTypedText="FAILOVER"
        confirmLabel="Trigger Failover"
        danger
        busy={submitting}
        onConfirm={async () => { await handleFailover(); }}
        onCancel={() => setShowConfirm(false)}
      />
    </div>
  );
}
