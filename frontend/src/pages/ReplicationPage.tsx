import React, { useCallback } from 'react';
import { GitBranch } from 'lucide-react';
import { infraApi } from '../api/client';
import { usePolling } from '../hooks/usePolling';
import {
  BarComparisonChart,
  DataTable,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';

export const ReplicationPage: React.FC = () => {
  const fetchReplication = useCallback(async () => {
    return infraApi.getReplicationOverview();
  }, []);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(
    fetchReplication,
    5000
  );

  const replicas = data?.replicas || [];
  const slots = data?.slots || [];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Replication Monitoring"
        subtitle="Streaming replication topology, WAL lag, replication slots, and desync detection"
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}

      <div className="stats-grid">
        <StatCard
          label="Primary Host"
          value={data?.primary_host || 'n/a'}
          sub={`LSN: ${data?.primary_lsn || 'n/a'}`}
          icon={<GitBranch size={15} color="var(--accent-primary)" />}
        />
        <StatCard label="Streaming Replicas" value={replicas.length} tone="info" />
        <StatCard
          label="Active Slots"
          value={`${slots.filter((s) => s.active).length} / ${slots.length}`}
          tone="success"
        />
        <StatCard
          label="Desync Status"
          value={data?.desync_detected ? 'DESYNC' : 'In Sync'}
          tone={data?.desync_detected ? 'error' : 'success'}
        />
      </div>

      {replicas.length > 0 && (
        <div className="card">
          <div className="card-header">
            <span className="card-title">Replica Lag (Bytes) vs 1MB Warning Threshold</span>
          </div>
          <BarComparisonChart
            data={replicas.map((r) => ({
              label: r.application_name || r.name || 'replica',
              measured: r.lag_bytes || 0,
              target: 1048576,
              unit: 'B',
            }))}
          />
        </div>
      )}

      <div className="card">
        <div className="card-header">
          <span className="card-title">Streaming Replicas</span>
        </div>
        {loading && !data ? (
          <LoadingSkeleton rows={3} />
        ) : (
          <DataTable
            rows={replicas}
            rowKey={(r, i) => r.application_name || r.name || String(i)}
            emptyTitle="No active streaming replicas"
            columns={[
              {
                key: 'name',
                header: 'Replica',
                render: (r) => <span style={{ fontWeight: 600 }}>{r.application_name || r.name || 'standby'}</span>,
              },
              { key: 'state', header: 'State', render: (r) => <StatusBadge status={r.state || 'streaming'} /> },
              { key: 'sync', header: 'Sync Mode', render: (r) => <StatusBadge status={r.sync_state || 'async'} /> },
              { key: 'replay', header: 'Replay LSN', render: (r) => <code className="mono">{r.replay_lsn || 'n/a'}</code> },
              {
                key: 'lag',
                header: 'Lag',
                render: (r) => (
                  <span className="mono">
                    {r.lag_bytes ?? 0} B {r.lag_ms !== undefined ? `(${r.lag_ms} ms)` : ''}
                  </span>
                ),
              },
            ]}
          />
        )}
      </div>

      <div className="card">
        <div className="card-header">
          <span className="card-title">Replication Slots</span>
        </div>
        <DataTable
          rows={slots}
          rowKey={(s) => s.slot_name}
          emptyTitle="No replication slots found"
          columns={[
            { key: 'name', header: 'Slot Name', render: (s) => <code className="mono">{s.slot_name}</code> },
            { key: 'type', header: 'Type', render: (s) => s.slot_type },
            {
              key: 'active',
              header: 'Status',
              render: (s) => <StatusBadge status={s.active ? 'active' : 'warning'} label={s.active ? 'Active' : 'Inactive'} />,
            },
            { key: 'restart', header: 'Restart LSN', render: (s) => <code className="mono">{s.restart_lsn || 'n/a'}</code> },
            { key: 'retained', header: 'Retained Bytes', render: (s) => <code className="mono">{s.retained_bytes ?? 0}</code> },
          ]}
        />
      </div>
    </div>
  );
};
