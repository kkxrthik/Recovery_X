import React, { useCallback, useState } from 'react';
import { HardDrive } from 'lucide-react';
import { infraApi, recoveryApi } from '../api/client';
import { usePolling } from '../hooks/usePolling';
import { ErrorBanner, LoadingSkeleton, PageHeader, StatCard, StatusBadge } from '../components/ui';

export const WalPage: React.FC = () => {
  const [selectedNode, setSelectedNode] = useState('primary');

  const fetchWal = useCallback(async () => {
    const [nodes, wal, archive] = await Promise.all([
      infraApi.listNodes().catch(() => []),
      infraApi.getNodeWAL(selectedNode).catch(() => null),
      recoveryApi.getArchiveStatus().catch(() => null),
    ]);
    return { nodes, wal, archive };
  }, [selectedNode]);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(fetchWal, 5000);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="WAL Intelligence"
        subtitle="Write-Ahead Log LSN progression, timelines, and pgBackRest archive status"
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
        actions={
          <select
            aria-label="Select Node"
            className="select"
            style={{ width: 'auto', minWidth: 180 }}
            value={selectedNode}
            onChange={(e) => setSelectedNode(e.target.value)}
          >
            {(data?.nodes || [{ name: 'primary' }, { name: 'replica1' }, { name: 'replica2' }]).map((n) => (
              <option key={n.name} value={n.name}>
                Node: {n.name}
              </option>
            ))}
          </select>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}

      {loading && !data ? (
        <LoadingSkeleton rows={4} />
      ) : (
        <>
          <div className="stats-grid">
            <StatCard
              label="Current / Replay LSN"
              value={data?.wal?.current_lsn || data?.wal?.replay_lsn || 'n/a'}
              icon={<HardDrive size={15} color="var(--accent-primary)" />}
            />
            <StatCard
              label="Timeline"
              value={data?.wal?.timeline ? `#${data.wal.timeline}` : 'n/a'}
              tone="info"
            />
            <StatCard
              label="Archived Ready"
              value={data?.wal?.archive_ready_count ?? 0}
              tone="success"
            />
            <StatCard
              label="Archive Failures"
              value={data?.wal?.archive_failed_count ?? 0}
              tone={(data?.wal?.archive_failed_count ?? 0) > 0 ? 'error' : 'success'}
            />
          </div>

          <div className="grid-2">
            <div className="card">
              <div className="card-header">
                <span className="card-title">Node WAL Telemetry ({selectedNode})</span>
                <StatusBadge status={data?.wal?.wal_replay_paused ? 'warning' : 'streaming'} label={data?.wal?.wal_replay_paused ? 'Paused' : 'Active'} />
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10, fontSize: 13 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span style={{ color: 'var(--text-secondary)' }}>Receive LSN</span>
                  <code className="mono">{data?.wal?.receive_lsn || 'n/a'}</code>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span style={{ color: 'var(--text-secondary)' }}>Replay LSN</span>
                  <code className="mono">{data?.wal?.replay_lsn || 'n/a'}</code>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span style={{ color: 'var(--text-secondary)' }}>Last Archived WAL</span>
                  <code className="mono">{data?.wal?.last_archived_wal || 'n/a'}</code>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span style={{ color: 'var(--text-secondary)' }}>Last Archived Time</span>
                  <span>{data?.wal?.last_archived_time || 'n/a'}</span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span style={{ color: 'var(--text-secondary)' }}>Last Failed WAL</span>
                  <code className="mono">{data?.wal?.last_failed_wal || 'none'}</code>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="card-header">
                <span className="card-title">pgBackRest WAL Archive Status</span>
              </div>
              <pre
                className="mono"
                style={{
                  fontSize: 12,
                  color: 'var(--text-secondary)',
                  background: 'var(--bg-surface)',
                  padding: 12,
                  borderRadius: 'var(--radius-sm)',
                  overflowX: 'auto',
                }}
              >
                {JSON.stringify(data?.archive || { status: 'no archive status returned' }, null, 2)}
              </pre>
            </div>
          </div>
        </>
      )}
    </div>
  );
};
