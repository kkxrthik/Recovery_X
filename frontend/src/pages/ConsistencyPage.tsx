import { useCallback, useEffect, useState } from 'react';
import { CheckCircle2, ChevronDown, ChevronRight, RefreshCw, ShieldCheck, XCircle } from 'lucide-react';
import { extractApiError, recoveryApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { ConsistencyCheckItem, ConsistencyReport, ManagedCluster } from '../types';
import {
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';

export function ConsistencyPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId } = useAuth();

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [report, setReport] = useState<ConsistencyReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});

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
      const data = await recoveryApi.getConsistency(clusterId);
      setReport(data);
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

  const toggleExpand = (key: string) => {
    setExpanded((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const checks = report?.checks || [];
  const physicalChecks = checks.filter((c) => c.category?.toLowerCase() === 'physical');
  const logicalChecks = checks.filter((c) => c.category?.toLowerCase() === 'logical');
  const otherChecks = checks.filter(
    (c) => !['physical', 'logical'].includes((c.category || '').toLowerCase()),
  );

  const renderCheckList = (title: string, items: ConsistencyCheckItem[], prefix: string) => (
    <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <div className="card-header">
        <h3 className="card-title">{title}</h3>
        <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
          {items.filter((i) => i.passed).length} / {items.length} passed
        </span>
      </div>
      {items.length === 0 ? (
        <div style={{ fontSize: 13, color: 'var(--text-muted)' }}>No checks in this category.</div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {items.map((item, idx) => {
            const key = `${prefix}-${idx}`;
            const isOpen = !!expanded[key];
            return (
              <div
                key={key}
                style={{
                  border: '1px solid var(--border-subtle)',
                  borderRadius: 6,
                  background: 'var(--bg-elevated)',
                  overflow: 'hidden',
                }}
              >
                <button
                  type="button"
                  onClick={() => toggleExpand(key)}
                  style={{
                    width: '100%',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 12,
                    padding: '10px 12px',
                    background: 'transparent',
                    border: 'none',
                    color: 'inherit',
                    cursor: 'pointer',
                    textAlign: 'left',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    {isOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                    {item.passed ? (
                      <CheckCircle2 size={16} color="var(--success)" />
                    ) : (
                      <XCircle size={16} color="var(--error)" />
                    )}
                    <span style={{ fontWeight: 600, fontSize: 13 }}>{item.name}</span>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                    <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{item.message}</span>
                    <StatusBadge status={item.passed ? 'passed' : 'failed'} />
                  </div>
                </button>
                {isOpen && (
                  <div
                    style={{
                      padding: '10px 14px',
                      borderTop: '1px solid var(--border-subtle)',
                      background: 'var(--bg-surface)',
                    }}
                  >
                    <pre
                      className="mono"
                      style={{
                        fontSize: 12,
                        margin: 0,
                        color: 'var(--text-secondary)',
                        whiteSpace: 'pre-wrap',
                        wordBreak: 'break-word',
                      }}
                    >
                      {JSON.stringify(item.details || { message: item.message, category: item.category }, null, 2)}
                    </pre>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Consistency Verification"
        subtitle="Physical (pgBackRest, WAL, timeline) and logical (checksums, tables, transactions) verification checks."
        actions={
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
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
            <button type="button" className="btn btn-secondary" onClick={() => void load()}>
              <RefreshCw size={15} /> Re-verify
            </button>
          </div>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : !report ? (
        <EmptyState
          title="No Consistency Report"
          description="Select a cluster to run or view physical and logical consistency checks."
        />
      ) : (
        <>
          <div className="grid grid-4">
            <StatCard
              label="Overall Health"
              value={report.overall_healthy ? 'Healthy' : 'Issues Detected'}
              tone={report.overall_healthy ? 'success' : 'error'}
              icon={<ShieldCheck size={18} />}
            />
            <StatCard
              label="Physical Checks"
              value={
                report.physical_consistent !== undefined
                  ? report.physical_consistent
                    ? 'Consistent'
                    : 'Failed'
                  : `${physicalChecks.filter((c) => c.passed).length}/${physicalChecks.length}`
              }
              tone={
                report.physical_consistent === false
                  ? 'error'
                  : report.physical_consistent === true
                    ? 'success'
                    : 'info'
              }
            />
            <StatCard
              label="Logical Checks"
              value={
                report.logical_consistent !== undefined
                  ? report.logical_consistent
                    ? 'Consistent'
                    : 'Failed'
                  : `${logicalChecks.filter((c) => c.passed).length}/${logicalChecks.length}`
              }
              tone={
                report.logical_consistent === false
                  ? 'error'
                  : report.logical_consistent === true
                    ? 'success'
                    : 'info'
              }
            />
            <StatCard
              label="Last Checked"
              value={report.checked_at ? new Date(report.checked_at).toLocaleTimeString() : '—'}
              sub={report.checked_at ? new Date(report.checked_at).toLocaleDateString() : undefined}
            />
          </div>

          {renderCheckList('Physical Consistency Checks', physicalChecks, 'phys')}
          {renderCheckList('Logical Consistency Checks', logicalChecks, 'log')}
          {otherChecks.length > 0 && renderCheckList('Additional Checks', otherChecks, 'other')}
        </>
      )}
    </div>
  );
}

export default ConsistencyPage;
