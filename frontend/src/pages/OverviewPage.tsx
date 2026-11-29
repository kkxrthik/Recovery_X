import React, { useCallback } from 'react';
import { Link } from 'react-router-dom';
import {
  Activity,
  Archive,
  Bell,
  Database,
  GitBranch,
  RotateCcw,
  Server,
  ShieldAlert,
} from 'lucide-react';
import { failoverApi, infraApi, platformApi, recoveryApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { usePolling } from '../hooks/usePolling';
import {
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';

export const OverviewPage: React.FC = () => {
  const { activeOrgId, activeClusterId } = useAuth();

  const fetchOverview = useCallback(async () => {
    const [
      health,
      managedClusters,
      clusterHealth,
      nodes,
      replication,
      backups,
      events,
      failovers,
      recoveries,
      notifications,
      coord,
    ] = await Promise.all([
      infraApi.getHealth(),
      saasApi.listManagedClusters(activeOrgId || undefined).catch(() => []),
      infraApi.getClusterHealth(activeClusterId).catch(() => null),
      infraApi.listNodes().catch(() => []),
      infraApi.getReplicationOverview().catch(() => null),
      recoveryApi.listBackups().catch(() => []),
      failoverApi.listEvents().catch(() => []),
      failoverApi.listFailovers().catch(() => []),
      recoveryApi.listRecoveries(activeClusterId).catch(() => []),
      platformApi.listNotifications().catch(() => []),
      failoverApi.getCoordinationStatus().catch(() => null),
    ]);

    return {
      health,
      managedClusters,
      clusterHealth,
      nodes,
      replication,
      backups,
      events,
      failovers,
      recoveries,
      notifications,
      coord,
    };
  }, [activeOrgId, activeClusterId]);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(
    fetchOverview,
    10000
  );

  if (loading && !data) {
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <PageHeader title="Infrastructure Overview" subtitle="Live PostgreSQL resilience telemetry" />
        <LoadingSkeleton rows={6} />
      </div>
    );
  }

  const nodes = data?.nodes || [];
  const primaryNodes = nodes.filter((n) => n.role?.toLowerCase() === 'primary' || n.is_primary);
  const replicaNodes = nodes.filter((n) => n.role?.toLowerCase() !== 'primary' && !n.is_primary);

  const healthyCount =
    data?.clusterHealth?.healthy_count ??
    nodes.filter((n) => ['healthy', 'ok', 'active'].includes((n.status || n.state || '').toLowerCase())).length;
  const suspectedCount =
    data?.clusterHealth?.suspected_count ??
    nodes.filter((n) => (n.status || n.state || '').toLowerCase() === 'suspected').length;
  const unavailableCount =
    data?.clusterHealth?.unavailable_count ??
    nodes.filter((n) => (n.status || n.state || '').toLowerCase() === 'unavailable').length;

  const replicas = data?.replication?.replicas || [];
  const maxLagBytes = Math.max(
    0,
    data?.clusterHealth?.max_replication_lag_bytes ?? 0,
    ...replicas.map((r) => r.lag_bytes || 0),
    ...replicaNodes.map((n) => n.lag_bytes || 0)
  );
  const maxLagMs = Math.max(
    0,
    data?.clusterHealth?.max_replication_lag_ms ?? 0,
    ...replicas.map((r) => r.lag_ms || 0),
    ...replicaNodes.map((n) => n.lag_ms || 0)
  );

  const backups = data?.backups || [];
  const latestBackup = backups[0];
  const verifiedBackups = backups.filter(
    (b) => b.verified || b.verification_status === 'verified' || b.status === 'completed'
  ).length;

  const activeRecoveries = (data?.recoveries || []).filter(
    (r) => !['COMPLETED', 'FAILED'].includes((r.state || '').toUpperCase())
  );

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Infrastructure Overview"
        subtitle={`Cluster: ${activeClusterId} · Control plane: ${data?.health?.status || 'unknown'} · Leader: ${data?.coord?.leader_id || 'n/a'}`}
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}

      <div className="stats-grid">
        <StatCard
          label="Managed Clusters"
          value={data?.managedClusters.length ?? 0}
          sub="Active tenant clusters"
          icon={<Database size={15} color="var(--accent-primary)" />}
        />
        <StatCard
          label="Healthy Nodes"
          value={healthyCount}
          tone="success"
          sub={`${primaryNodes.length} primary · ${replicaNodes.length} replicas`}
          icon={<Server size={15} color="var(--success)" />}
        />
        <StatCard
          label="Suspected / Unavailable"
          value={`${suspectedCount} / ${unavailableCount}`}
          tone={unavailableCount > 0 ? 'error' : suspectedCount > 0 ? 'warning' : 'default'}
          sub="Failure detector states"
          icon={<ShieldAlert size={15} color="var(--warning)" />}
        />
        <StatCard
          label="Max Replication Lag"
          value={maxLagMs > 0 ? `${maxLagMs} ms` : `${maxLagBytes} B`}
          tone={maxLagMs > 5000 ? 'warning' : 'info'}
          sub={`${replicas.length} streaming replicas`}
          icon={<GitBranch size={15} color="var(--info)" />}
        />
        <StatCard
          label="Backup Health"
          value={`${verifiedBackups}/${backups.length}`}
          tone={backups.length > 0 ? 'success' : 'warning'}
          sub={latestBackup ? `Latest: ${latestBackup.type} (${latestBackup.status})` : 'No backups recorded'}
          icon={<Archive size={15} color="var(--success)" />}
        />
        <StatCard
          label="Active Recoveries"
          value={activeRecoveries.length}
          tone={activeRecoveries.length > 0 ? 'info' : 'default'}
          sub={`${data?.recoveries.length ?? 0} total recovery runs`}
          icon={<RotateCcw size={15} color="var(--info)" />}
        />
      </div>

      <div className="grid-2">
        <div className="card">
          <div className="card-header">
            <span className="card-title">Primary &amp; Replica Health</span>
            <Link to="/nodes" className="btn btn-ghost btn-sm">View all nodes</Link>
          </div>
          {nodes.length === 0 ? (
            <EmptyState title="No cluster nodes reported" />
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>Node</th>
                    <th>Role</th>
                    <th>Status</th>
                    <th>WAL / Lag</th>
                  </tr>
                </thead>
                <tbody>
                  {nodes.map((n) => (
                    <tr key={n.name}>
                      <td>
                        <div style={{ fontWeight: 600 }}>{n.name}</div>
                        <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                          {n.host}:{n.port}
                        </div>
                      </td>
                      <td><StatusBadge status={n.role} /></td>
                      <td><StatusBadge status={n.status || n.state} /></td>
                      <td className="mono" style={{ fontSize: 12 }}>
                        {n.wal_lsn || (n.lag_ms !== undefined ? `${n.lag_ms} ms` : '0 B')}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <div className="card">
          <div className="card-header">
            <span className="card-title">WAL Replay &amp; Replication Status</span>
            <Link to="/replication" className="btn btn-ghost btn-sm">Details</Link>
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
              <span style={{ color: 'var(--text-secondary)' }}>Primary LSN</span>
              <span className="mono">{data?.replication?.primary_lsn || 'n/a'}</span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
              <span style={{ color: 'var(--text-secondary)' }}>WAL Replay Status</span>
              <StatusBadge status={data?.clusterHealth?.wal_replay_status || (replicas.length > 0 ? 'streaming' : 'unknown')} />
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
              <span style={{ color: 'var(--text-secondary)' }}>Desync Detected</span>
              <StatusBadge status={data?.replication?.desync_detected ? 'error' : 'ok'} label={data?.replication?.desync_detected ? 'Yes' : 'No'} />
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
              <span style={{ color: 'var(--text-secondary)' }}>Active Replication Slots</span>
              <span>{(data?.replication?.slots || []).filter((s) => s.active).length} / {(data?.replication?.slots || []).length}</span>
            </div>
          </div>
        </div>
      </div>

      <div className="grid-3">
        <div className="card">
          <div className="card-header">
            <span className="card-title">Recent Failures</span>
            <Activity size={15} color="var(--text-muted)" />
          </div>
          {(data?.events || []).length === 0 ? (
            <EmptyState title="No recent failure events" />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {(data?.events || []).slice(0, 5).map((ev) => (
                <div key={ev.id} style={{ borderBottom: '1px solid var(--border-color)', paddingBottom: 8 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <span style={{ fontWeight: 600, fontSize: 13 }}>{ev.node_name || ev.node_id || 'cluster'}</span>
                    <StatusBadge status={ev.to_state || ev.severity || 'warning'} />
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 2 }}>
                    {ev.reason || ev.event_type || 'State transition'}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="card">
          <div className="card-header">
            <span className="card-title">Recent Failovers</span>
            <Link to="/failover" className="btn btn-ghost btn-sm">History</Link>
          </div>
          {(data?.failovers || []).length === 0 ? (
            <EmptyState title="No failovers recorded" />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {(data?.failovers || []).slice(0, 5).map((f) => (
                <div key={f.id} style={{ borderBottom: '1px solid var(--border-color)', paddingBottom: 8 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <span style={{ fontWeight: 600, fontSize: 13 }}>
                      {f.old_primary_id || 'primary'} → {f.new_primary_id || f.selected_replica_id || 'pending'}
                    </span>
                    <StatusBadge status={f.state} />
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 2 }}>
                    {f.reason || f.trigger_type || 'failover'} · {f.duration_ms ? `${f.duration_ms}ms` : 'in progress'}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="card">
          <div className="card-header">
            <span className="card-title">Recent Alerts</span>
            <Bell size={15} color="var(--text-muted)" />
          </div>
          {(data?.notifications || []).length === 0 ? (
            <EmptyState title="No recent alerts" />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {(data?.notifications || []).slice(0, 5).map((n) => (
                <div key={n.id} style={{ borderBottom: '1px solid var(--border-color)', paddingBottom: 8 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <span style={{ fontWeight: 600, fontSize: 13 }}>{n.title}</span>
                    <StatusBadge status={n.severity} />
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 2 }}>
                    {n.message}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
