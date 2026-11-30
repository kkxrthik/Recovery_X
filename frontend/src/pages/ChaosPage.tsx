import { useCallback, useEffect, useState } from 'react';
import { CheckCircle2, Flame, Plus, XCircle } from 'lucide-react';
import { extractApiError, platformApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { ChaosResult, ManagedCluster } from '../types';
import {
  DataTable,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { Column } from '../components/ui';

export function ChaosPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId, hasMinRole } = useAuth();
  const canOperate = hasMinRole('OPERATOR');

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [results, setResults] = useState<ChaosResult[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<ChaosResult | null>(null);

  const [showForm, setShowForm] = useState(false);
  const [scenario, setScenario] = useState('primary_kill');
  const [status, setStatus] = useState('passed');
  const [summary, setSummary] = useState('');
  const [submitting, setSubmitting] = useState(false);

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
      const list = await platformApi.listChaosResults(clusterId || undefined);
      setResults(list);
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
  }, [load]);

  const handleRecord = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!clusterId || !scenario.trim() || !summary.trim()) return;
    setSubmitting(true);
    try {
      await platformApi.recordChaosResult(clusterId, {
        scenario: scenario.trim(),
        status,
        summary: summary.trim(),
      });
      setShowForm(false);
      setSummary('');
      await load();
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setSubmitting(false);
    }
  };

  const passed = results.filter((r) => r.status === 'passed' || r.status === 'completed').length;
  const failed = results.filter((r) => r.status === 'failed' || r.status === 'error').length;

  const columns: Column<ChaosResult>[] = [
    {
      key: 'id',
      header: 'ID',
      render: (r) => <code className="mono">{r.id.slice(0, 8)}…</code>,
    },
    {
      key: 'scenario',
      header: 'Scenario',
      render: (r) => <span style={{ fontWeight: 600 }}>{r.scenario}</span>,
    },
    {
      key: 'status',
      header: 'Status',
      render: (r) => <StatusBadge status={r.status} />,
    },
    {
      key: 'summary',
      header: 'Summary',
      render: (r) => (
        <span style={{ maxWidth: 280, display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
          {r.summary}
        </span>
      ),
    },
    {
      key: 'started_at',
      header: 'Started',
      render: (r) => (r.started_at ? new Date(r.started_at).toLocaleString() : '—'),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Chaos Testing"
        subtitle="Fault-injection experiment history and resilience verification."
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
              <button type="button" className="btn btn-primary" onClick={() => setShowForm(true)}>
                <Plus size={15} /> Record Chaos Result
              </button>
            )}
          </div>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      <div className="grid grid-3">
        <StatCard label="Total Experiments" value={results.length} icon={<Flame size={18} />} />
        <StatCard label="Passed" value={passed} tone="success" icon={<CheckCircle2 size={18} />} />
        <StatCard label="Failed" value={failed} tone="error" icon={<XCircle size={18} />} />
      </div>

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : results.length === 0 ? (
        <EmptyState
          title="No Chaos Results"
          description="No chaos testing experiments have been recorded yet."
        />
      ) : (
        <div className="card">
          <DataTable<ChaosResult>
            rows={results}
            columns={columns}
            rowKey={(r) => r.id}
            searchPlaceholder="Filter chaos results by scenario, status, or summary..."
            searchFilter={(r, q) =>
              [r.scenario, r.status, r.summary, r.cluster_id].some((v) => v?.toLowerCase().includes(q))
            }
            onRowClick={(r) => setSelected(r)}
          />
        </div>
      )}

      {selected && (
        <div className="modal-backdrop" onClick={() => setSelected(null)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h3 className="modal-title">Chaos Experiment Detail</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>
                ✕
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
              <div><strong>ID:</strong> <code className="mono">{selected.id}</code></div>
              <div><strong>Scenario:</strong> {selected.scenario}</div>
              <div><strong>Status:</strong> <StatusBadge status={selected.status} /></div>
              <div><strong>Summary:</strong> {selected.summary}</div>
              <div><strong>Started:</strong> {selected.started_at ? new Date(selected.started_at).toLocaleString() : '—'}</div>
              <div><strong>Completed:</strong> {selected.completed_at ? new Date(selected.completed_at).toLocaleString() : '—'}</div>
              {selected.details && (
                <pre className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)', whiteSpace: 'pre-wrap' }}>
                  {JSON.stringify(selected.details, null, 2)}
                </pre>
              )}
            </div>
          </div>
        </div>
      )}

      {showForm && canOperate && (
        <div className="modal-backdrop" onClick={() => setShowForm(false)}>
          <form className="modal" onClick={(e) => e.stopPropagation()} onSubmit={(e) => void handleRecord(e)}>
            <div className="modal-header">
              <h3 className="modal-title">Record Chaos Experiment Result</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowForm(false)}>
                ✕
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div className="field">
                <label className="field-label">Scenario *</label>
                <input
                  type="text"
                  className="input"
                  value={scenario}
                  onChange={(e) => setScenario(e.target.value)}
                  placeholder="e.g. primary_kill, network_partition, disk_full"
                  required
                />
              </div>
              <div className="field">
                <label className="field-label">Status *</label>
                <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
                  <option value="passed">passed</option>
                  <option value="failed">failed</option>
                  <option value="running">running</option>
                </select>
              </div>
              <div className="field">
                <label className="field-label">Summary *</label>
                <textarea
                  className="input"
                  rows={3}
                  value={summary}
                  onChange={(e) => setSummary(e.target.value)}
                  placeholder="Describe observed failover/recovery behavior..."
                  required
                />
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setShowForm(false)}>
                Cancel
              </button>
              <button type="submit" className="btn btn-primary" disabled={submitting}>
                {submitting ? 'Saving...' : 'Save Result'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}

export default ChaosPage;
