import React, { useCallback, useState } from 'react';
import { Cpu, Lock, Unlock, Wrench } from 'lucide-react';
import { extractApiError, failoverApi, infraApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { usePolling } from '../hooks/usePolling';
import {
  DataTable,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { ClusterNode } from '../types';

export const NodesPage: React.FC = () => {
  const { hasMinRole } = useAuth();
  const canOperate = hasMinRole('OPERATOR');
  const [busyNode, setBusyNode] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);
  const [actionErr, setActionErr] = useState<string | null>(null);

  const fetchNodes = useCallback(async () => {
    const [nodes, fencing] = await Promise.all([
      infraApi.listNodes(),
      failoverApi.getFencingStatus().catch(() => null),
    ]);
    return { nodes, fencing };
  }, []);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(fetchNodes, 5000);

  const fencedMap = new Map((data?.fencing?.nodes || []).map((f) => [f.node_id, f]));

  const toggleFence = async (nodeId: string, currentlyFenced: boolean) => {
    setBusyNode(nodeId);
    setActionErr(null);
    setFeedback(null);
    try {
      if (currentlyFenced) {
        await failoverApi.unfenceNode(nodeId, 'Operator unfence from dashboard');
        setFeedback(`Node ${nodeId} unfenced.`);
      } else {
        await failoverApi.fenceNode(nodeId, 'Operator fence from dashboard');
        setFeedback(`Node ${nodeId} fenced.`);
      }
      await refresh();
    } catch (err) {
      setActionErr(extractApiError(err, 'Fencing action failed'));
    } finally {
      setBusyNode(null);
    }
  };

  const toggleMaintenance = async (node: ClusterNode) => {
    const inMaint = (node.status || node.state || '').toLowerCase() === 'maintenance';
    setBusyNode(node.name);
    setActionErr(null);
    setFeedback(null);
    try {
      await infraApi.setNodeMaintenance(node.name, !inMaint, 'Dashboard toggle');
      setFeedback(`Maintenance mode ${!inMaint ? 'enabled' : 'disabled'} for ${node.name}.`);
      await refresh();
    } catch (err) {
      setActionErr(extractApiError(err, 'Maintenance toggle failed'));
    } finally {
      setBusyNode(null);
    }
  };

  const nodes = data?.nodes || [];
  const healthy = nodes.filter((n) => ['healthy', 'ok', 'active'].includes((n.status || n.state || '').toLowerCase())).length;
  const fencedCount = (data?.fencing?.nodes || []).filter((f) => f.fenced).length;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Node Health Monitoring"
        subtitle="Real-time PostgreSQL node states, fencing controls, and maintenance mode"
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}
      {actionErr && <ErrorBanner message={actionErr} />}
      {feedback && <div className="banner banner-success">{feedback}</div>}

      <div className="stats-grid">
        <StatCard label="Total Nodes" value={nodes.length} icon={<Cpu size={15} color="var(--accent-primary)" />} />
        <StatCard label="Healthy" value={healthy} tone="success" />
        <StatCard label="Fenced Nodes" value={fencedCount} tone={fencedCount > 0 ? 'error' : 'default'} />
      </div>

      <div className="card">
        {loading && !data ? (
          <LoadingSkeleton rows={4} />
        ) : (
          <DataTable<ClusterNode>
            rows={nodes}
            rowKey={(n) => n.name}
            searchPlaceholder="Filter nodes by name or host..."
            searchFilter={(n, q) =>
              n.name.toLowerCase().includes(q) || n.host.toLowerCase().includes(q)
            }
            columns={[
              {
                key: 'name',
                header: 'Node',
                render: (n) => (
                  <div>
                    <div style={{ fontWeight: 600 }}>{n.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {n.host}:{n.port}
                    </div>
                  </div>
                ),
              },
              { key: 'role', header: 'Role', render: (n) => <StatusBadge status={n.role} /> },
              { key: 'status', header: 'Health State', render: (n) => <StatusBadge status={n.status || n.state} /> },
              {
                key: 'fenced',
                header: 'Fencing',
                render: (n) => {
                  const f = fencedMap.get(n.name);
                  return f?.fenced ? (
                    <StatusBadge status="fenced" label="Fenced" />
                  ) : (
                    <StatusBadge status="ok" label="Unfenced" />
                  );
                },
              },
              {
                key: 'lsn',
                header: 'WAL / Lag',
                render: (n) => (
                  <span className="mono" style={{ fontSize: 12 }}>
                    {n.wal_lsn || `${n.lag_bytes ?? 0} B`}
                  </span>
                ),
              },
              {
                key: 'actions',
                header: 'Controls',
                render: (n) => {
                  if (!canOperate) return <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>Read-only</span>;
                  const isFenced = Boolean(fencedMap.get(n.name)?.fenced);
                  return (
                    <div style={{ display: 'flex', gap: 6 }}>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        disabled={busyNode === n.name}
                        onClick={() => void toggleMaintenance(n)}
                      >
                        <Wrench size={12} /> Maint
                      </button>
                      <button
                        type="button"
                        className={`btn btn-sm ${isFenced ? 'btn-primary' : 'btn-danger'}`}
                        disabled={busyNode === n.name}
                        onClick={() => void toggleFence(n.name, isFenced)}
                      >
                        {isFenced ? <Unlock size={12} /> : <Lock size={12} />}
                        {isFenced ? 'Unfence' : 'Fence'}
                      </button>
                    </div>
                  );
                },
              },
            ]}
          />
        )}
      </div>
    </div>
  );
};
