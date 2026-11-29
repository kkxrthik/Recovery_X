import React, { useCallback, useState } from 'react';
import { ArrowRight, Crown, Database, Lock, Network } from 'lucide-react';
import { failoverApi, infraApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { usePolling } from '../hooks/usePolling';
import { EmptyState, ErrorBanner, LoadingSkeleton, PageHeader, StatusBadge } from '../components/ui';
import type { ClusterNode } from '../types';

export const TopologyPage: React.FC = () => {
  const { activeClusterId } = useAuth();
  const [selectedNodeName, setSelectedNodeName] = useState<string | null>(null);

  const fetchTopology = useCallback(async () => {
    const [nodes, replication, coord, fencing, failovers, clusterPrimary] = await Promise.all([
      infraApi.listNodes(),
      infraApi.getReplicationOverview().catch(() => null),
      failoverApi.getCoordinationStatus().catch(() => null),
      failoverApi.getFencingStatus().catch(() => null),
      failoverApi.listFailovers().catch(() => []),
      infraApi.getClusterPrimary(activeClusterId).catch(() => null),
    ]);
    return { nodes, replication, coord, fencing, failovers, clusterPrimary };
  }, [activeClusterId]);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(
    fetchTopology,
    5000
  );

  if (loading && !data) {
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <PageHeader title="Cluster Topology" subtitle="Interactive PostgreSQL replication & leadership graph" />
        <LoadingSkeleton rows={5} />
      </div>
    );
  }

  const nodes = data?.nodes || [];
  const primary =
    nodes.find((n) => n.role?.toLowerCase() === 'primary' || n.is_primary) || nodes[0];
  const replicas = nodes.filter((n) => n.name !== primary?.name);
  const fencedMap = new Map(
    (data?.fencing?.nodes || []).map((f) => [f.node_id, f])
  );
  const replMap = new Map(
    (data?.replication?.replicas || []).map((r) => [r.application_name || r.name || '', r])
  );
  const inspected: ClusterNode | undefined =
    nodes.find((n) => n.name === selectedNodeName) || primary;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Cluster Topology"
        subtitle={`Live replication graph for ${activeClusterId} · Controller leader: ${data?.coord?.leader_id || 'unknown'}`}
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}

      <div className="card">
        <div className="card-header">
          <span className="card-title">Replication &amp; Leadership Graph</span>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <StatusBadge status={data?.coord?.healthy ? 'healthy' : 'warning'} label={`etcd leader: ${data?.coord?.leader_id || 'n/a'}`} />
            {data?.replication?.timeline && (
              <span className="badge badge-accent">Timeline #{data.replication.timeline}</span>
            )}
          </div>
        </div>

        {nodes.length === 0 ? (
          <EmptyState title="No topology nodes available" />
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 20, padding: '8px 0' }}>
            {primary && (
              <div style={{ display: 'flex', justifyContent: 'center' }}>
                <button
                  type="button"
                  onClick={() => setSelectedNodeName(primary.name)}
                  style={{
                    textAlign: 'left',
                    cursor: 'pointer',
                    background: 'var(--bg-surface-alt)',
                    border: `2px solid ${inspected?.name === primary.name ? 'var(--accent-primary)' : 'var(--success)'}`,
                    borderRadius: 'var(--radius-md)',
                    padding: '14px 20px',
                    minWidth: 280,
                    color: 'var(--text-primary)',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 700 }}>
                      <Crown size={16} color="var(--warning)" />
                      {primary.name}
                    </span>
                    <StatusBadge status={primary.status || primary.state || 'healthy'} />
                  </div>
                  <div className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 6 }}>
                    {primary.host}:{primary.port} · WAL: {data?.replication?.primary_lsn || primary.wal_lsn || 'n/a'}
                  </div>
                </button>
              </div>
            )}

            <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', gap: 8, color: 'var(--text-muted)', fontSize: 12 }}>
              <Network size={14} />
              <span>Streaming WAL Replication ({replicas.length} standby {replicas.length === 1 ? 'node' : 'nodes'})</span>
            </div>

            <div className="grid-2">
              {replicas.map((rep) => {
                const fenced = fencedMap.get(rep.name)?.fenced;
                const replInfo = replMap.get(rep.name);
                return (
                  <button
                    key={rep.name}
                    type="button"
                    onClick={() => setSelectedNodeName(rep.name)}
                    style={{
                      textAlign: 'left',
                      cursor: 'pointer',
                      background: 'var(--bg-surface)',
                      border: `1px solid ${
                        fenced
                          ? 'var(--error)'
                          : inspected?.name === rep.name
                          ? 'var(--accent-primary)'
                          : 'var(--border-color)'
                      }`,
                      borderRadius: 'var(--radius-md)',
                      padding: 14,
                      color: 'var(--text-primary)',
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
                        <Database size={15} color="var(--info)" />
                        {rep.name}
                      </span>
                      <div style={{ display: 'flex', gap: 6 }}>
                        {fenced && (
                          <span className="badge badge-error">
                            <Lock size={10} /> FENCED
                          </span>
                        )}
                        <StatusBadge status={rep.status || rep.state} />
                      </div>
                    </div>
                    <div className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 6 }}>
                      {rep.host}:{rep.port} · {replInfo?.state || 'streaming'} ({replInfo?.sync_state || 'async'})
                    </div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 4 }}>
                      Replay LSN: {replInfo?.replay_lsn || rep.wal_lsn || 'n/a'} · Lag: {replInfo?.lag_bytes ?? rep.lag_bytes ?? 0} B
                    </div>
                  </button>
                );
              })}
            </div>
          </div>
        )}
      </div>

      <div className="grid-2">
        <div className="card">
          <div className="card-header">
            <span className="card-title">Selected Node Telemetry: {inspected?.name || 'None'}</span>
          </div>
          {inspected ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 13 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-secondary)' }}>Role</span>
                <StatusBadge status={inspected.role} />
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-secondary)' }}>Health State</span>
                <StatusBadge status={inspected.status || inspected.state} />
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-secondary)' }}>Address</span>
                <code className="mono">{inspected.host}:{inspected.port}</code>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-secondary)' }}>Fenced</span>
                <StatusBadge status={fencedMap.get(inspected.name)?.fenced ? 'fenced' : 'ok'} label={fencedMap.get(inspected.name)?.fenced ? 'Yes' : 'No'} />
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-secondary)' }}>WAL LSN</span>
                <code className="mono">{inspected.wal_lsn || data?.replication?.primary_lsn || 'n/a'}</code>
              </div>
            </div>
          ) : (
            <EmptyState title="Select a node to inspect" />
          )}
        </div>

        <div className="card">
          <div className="card-header">
            <span className="card-title">Recent Failover Transitions</span>
          </div>
          {(data?.failovers || []).length === 0 ? (
            <EmptyState title="No failover transitions recorded" />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {(data?.failovers || []).slice(0, 5).map((f) => (
                <div key={f.id} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', borderBottom: '1px solid var(--border-color)', paddingBottom: 8 }}>
                  <div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 600, fontSize: 13 }}>
                      <span>{f.old_primary_id || 'old-primary'}</span>
                      <ArrowRight size={13} />
                      <span>{f.new_primary_id || f.selected_replica_id || 'pending'}</span>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {new Date(f.started_at).toLocaleString()} · {f.reason || f.trigger_type}
                    </div>
                  </div>
                  <StatusBadge status={f.state} />
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
