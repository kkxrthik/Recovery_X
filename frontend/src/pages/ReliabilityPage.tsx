import { useCallback, useEffect, useState } from 'react';
import { BarChart3, CheckCircle2, Clock, ShieldAlert, Target } from 'lucide-react';
import { extractApiError, platformApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { ManagedCluster, RTORPOAnalytics } from '../types';
import {
  BarComparisonChart,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { BarDatum } from '../components/ui';

export function ReliabilityPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId } = useAuth();

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [data, setData] = useState<RTORPOAnalytics | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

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
      const res = await platformApi.getRTORPOAnalytics(clusterId || undefined);
      setData(res);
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

  const a = data?.analytics;
  const sloTargetSec = a?.slo_target_rto_ms ? Math.round(a.slo_target_rto_ms / 1000) : data?.slo?.max_rto;

  const chartData: BarDatum[] = a
    ? [
        {
          label: 'Avg Failover RTO',
          measured: Number((a.avg_failover_rto_ms / 1000).toFixed(2)),
          target: sloTargetSec,
          unit: 's',
        },
        {
          label: 'Max Failover RTO',
          measured: Number((a.max_failover_rto_ms / 1000).toFixed(2)),
          target: sloTargetSec,
          unit: 's',
        },
        {
          label: 'Avg Recovery RTO',
          measured: Number((a.avg_recovery_rto_ms / 1000).toFixed(2)),
          target: sloTargetSec,
          unit: 's',
        },
        {
          label: 'Max Recovery RTO',
          measured: Number((a.max_recovery_rto_ms / 1000).toFixed(2)),
          target: sloTargetSec,
          unit: 's',
        },
      ]
    : [];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Reliability &amp; RTO/RPO Analytics"
        subtitle="Measured failover/recovery durations compared against configured SLO targets."
        actions={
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
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : !a ? (
        <EmptyState
          title="No Analytics Available"
          description="No RTO/RPO measurements have been recorded for this selection."
        />
      ) : (
        <>
          <div className="grid grid-4">
            <StatCard
              label="SLO Compliance"
              value={a.slo_compliant ? 'Compliant' : 'Breached'}
              tone={a.slo_compliant ? 'success' : 'error'}
              icon={<CheckCircle2 size={18} />}
            />
            <StatCard
              label="Measured Avg Failover RTO"
              value={`${(a.avg_failover_rto_ms / 1000).toFixed(2)}s`}
              sub={`${a.completed_failovers}/${a.total_failovers} completed`}
              icon={<Clock size={18} />}
            />
            <StatCard
              label="Measured Avg Recovery RTO"
              value={`${(a.avg_recovery_rto_ms / 1000).toFixed(2)}s`}
              sub={`${a.completed_recoveries}/${a.total_recoveries} completed`}
              icon={<BarChart3 size={18} />}
            />
            <StatCard
              label="Latest Backup Age"
              value={a.latest_backup_age_sec != null ? `${a.latest_backup_age_sec}s` : '—'}
              sub={`Zero-loss events: ${a.zero_data_loss_count} | Potential loss: ${a.potential_loss_count}`}
              tone={a.potential_loss_count > 0 ? 'warning' : 'success'}
              icon={<ShieldAlert size={18} />}
            />
          </div>

          <div className="card">
            <div className="card-header">
              <h3 className="card-title">Measured RTO vs. Configured SLO Target</h3>
              <StatusBadge
                status={a.slo_compliant ? 'passed' : 'failed'}
                label={a.slo_compliant ? 'SLO Met' : 'SLO Exceeded'}
              />
            </div>
            <BarComparisonChart data={chartData} height={210} />
          </div>

          <div className="grid grid-2">
            <div className="card">
              <div className="card-header">
                <h3 className="card-title">Measured Outcomes</h3>
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
                <div><strong>Total Failovers:</strong> {a.total_failovers} ({a.completed_failovers} completed)</div>
                <div><strong>Max Failover RTO:</strong> {(a.max_failover_rto_ms / 1000).toFixed(2)}s</div>
                <div><strong>Total Recoveries:</strong> {a.total_recoveries} ({a.completed_recoveries} completed)</div>
                <div><strong>Max Recovery RTO:</strong> {(a.max_recovery_rto_ms / 1000).toFixed(2)}s</div>
                <div><strong>Zero Data Loss Events:</strong> {a.zero_data_loss_count}</div>
                <div><strong>Potential Data Loss Events:</strong> {a.potential_loss_count}</div>
                <div><strong>Calculated At:</strong> {a.calculated_at ? new Date(a.calculated_at).toLocaleString() : '—'}</div>
              </div>
            </div>

            <div className="card">
              <div className="card-header">
                <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <Target size={16} /> Configured SLO Targets
                </h3>
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
                <div>
                  <strong>Target RTO:</strong>{' '}
                  {a.slo_target_rto_ms ? `${(a.slo_target_rto_ms / 1000).toFixed(1)}s` : data?.slo?.max_rto ? `${data.slo.max_rto}s` : '—'}
                </div>
                <div>
                  <strong>Target RPO:</strong>{' '}
                  {data?.slo?.max_rpo != null ? `${data.slo.max_rpo}s` : '—'}
                </div>
                <div>
                  <strong>Availability Target:</strong>{' '}
                  {data?.slo?.availability != null ? `${data.slo.availability}%` : '—'}
                </div>
              </div>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

export default ReliabilityPage;
