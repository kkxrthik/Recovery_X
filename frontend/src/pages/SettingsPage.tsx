import { useCallback, useEffect, useState } from 'react';
import { Download, FileText, Save, Settings as SettingsIcon } from 'lucide-react';
import { extractApiError, platformApi, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { AuditRecord, ManagedCluster } from '../types';
import {
  DataTable,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatusBadge,
} from '../components/ui';
import type { Column } from '../components/ui';

type ConfigSection =
  | 'backup'
  | 'wal_archiving'
  | 'monitoring'
  | 'failover_policy'
  | 'recovery_policy'
  | 'notification';

const SECTION_LABELS: Record<ConfigSection, string> = {
  backup: 'Backup Policy',
  wal_archiving: 'WAL Archiving',
  monitoring: 'Monitoring & Thresholds',
  failover_policy: 'Failover Policy',
  recovery_policy: 'Recovery Policy',
  notification: 'Notification Settings',
};

export function SettingsPage() {
  const { activeOrgId, activeClusterId, setActiveClusterId, hasMinRole } = useAuth();
  const isAdmin = hasMinRole('ADMIN');

  const [clusters, setClusters] = useState<ManagedCluster[]>([]);
  const [clusterId, setClusterId] = useState<string>(activeClusterId || '');
  const [cluster, setCluster] = useState<ManagedCluster | null>(null);
  const [section, setSection] = useState<ConfigSection>('backup');
  const [configText, setConfigText] = useState('{}');
  const [savingConfig, setSavingConfig] = useState(false);
  const [configMsg, setConfigMsg] = useState<string | null>(null);

  const [auditLogs, setAuditLogs] = useState<AuditRecord[]>([]);
  const [loadingAudit, setLoadingAudit] = useState(true);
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

  const loadClusterConfig = useCallback(async () => {
    if (!clusterId) return;
    try {
      const c = await saasApi.getManagedCluster(clusterId);
      setCluster(c);
      const sectionMap: Record<ConfigSection, Record<string, unknown>> = {
        backup: c.backup_config || {},
        wal_archiving: c.wal_archiving_config || {},
        monitoring: c.monitoring_config || {},
        failover_policy: c.failover_policy || {},
        recovery_policy: c.recovery_policy || {},
        notification: c.notification_config || {},
      };
      setConfigText(JSON.stringify(sectionMap[section], null, 2));
    } catch (err) {
      setError(extractApiError(err));
    }
  }, [clusterId, section]);

  const loadAudit = useCallback(async () => {
    setLoadingAudit(true);
    try {
      const records = await platformApi.listAuditLogs({
        organization_id: activeOrgId || undefined,
        limit: 100,
      });
      setAuditLogs(records);
      setError(null);
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setLoadingAudit(false);
    }
  }, [activeOrgId]);

  useEffect(() => {
    void loadClusterConfig();
  }, [loadClusterConfig]);

  useEffect(() => {
    void loadAudit();
  }, [loadAudit]);

  const handleSaveConfig = async () => {
    if (!clusterId || !isAdmin) return;
    setSavingConfig(true);
    setConfigMsg(null);
    setError(null);
    try {
      const parsed = JSON.parse(configText) as Record<string, unknown>;
      await saasApi.updateClusterConfig(clusterId, section, parsed);
      setConfigMsg(`Saved ${SECTION_LABELS[section]} configuration.`);
      await loadClusterConfig();
      await loadAudit();
    } catch (err) {
      setError(err instanceof SyntaxError ? `Invalid JSON: ${err.message}` : extractApiError(err));
    } finally {
      setSavingConfig(false);
    }
  };

  const handleExportCsv = async () => {
    try {
      const blob = await platformApi.exportAuditCsv();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `recoverx-audit-${new Date().toISOString().slice(0, 10)}.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(extractApiError(err));
    }
  };

  const auditColumns: Column<AuditRecord>[] = [
    {
      key: 'created_at',
      header: 'Timestamp',
      render: (r) => (r.created_at ? new Date(r.created_at).toLocaleString() : '—'),
    },
    {
      key: 'actor',
      header: 'Actor',
      render: (r) => <span style={{ fontWeight: 600 }}>{r.actor}</span>,
    },
    {
      key: 'role',
      header: 'Role',
      render: (r) => (r.role ? <StatusBadge status={r.role} label={r.role} /> : '—'),
    },
    {
      key: 'action',
      header: 'Action',
      render: (r) => <code className="mono">{r.action}</code>,
    },
    {
      key: 'target',
      header: 'Target',
      render: (r) => <code className="mono">{r.target}</code>,
    },
    {
      key: 'status',
      header: 'Status',
      render: (r) => <StatusBadge status={r.status} />,
    },
    {
      key: 'details',
      header: 'Details',
      render: (r) => (
        <span style={{ maxWidth: 240, display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
          {r.details || '—'}
        </span>
      ),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Settings &amp; Audit Log"
        subtitle="Manage cluster resilience policies and inspect privileged audit trails."
      />

      {error && <ErrorBanner message={error} onRetry={() => void loadAudit()} />}
      {configMsg && (
        <div className="banner banner-info" role="status">
          <span>{configMsg}</span>
        </div>
      )}

      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="card-header">
          <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <SettingsIcon size={16} /> Cluster Configuration
          </h3>
          <div style={{ display: 'flex', gap: 8 }}>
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
            <select
              className="select"
              aria-label="Select config section"
              value={section}
              onChange={(e) => setSection(e.target.value as ConfigSection)}
            >
              {(Object.keys(SECTION_LABELS) as ConfigSection[]).map((key) => (
                <option key={key} value={key}>
                  {SECTION_LABELS[key]}
                </option>
              ))}
            </select>
          </div>
        </div>

        {!cluster ? (
          <EmptyState title="No Cluster Selected" description="Select a managed cluster to inspect or update policy settings." />
        ) : (
          <>
            <textarea
              className="input mono"
              rows={10}
              value={configText}
              onChange={(e) => setConfigText(e.target.value)}
              readOnly={!isAdmin}
              style={{ fontSize: 12 }}
            />
            {isAdmin && (
              <div>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={savingConfig}
                  onClick={() => void handleSaveConfig()}
                >
                  <Save size={15} /> {savingConfig ? 'Saving...' : `Save ${SECTION_LABELS[section]}`}
                </button>
              </div>
            )}
          </>
        )}
      </div>

      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="card-header">
          <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <FileText size={16} /> Audit History
          </h3>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleExportCsv()}>
            <Download size={14} /> Export CSV
          </button>
        </div>

        {loadingAudit ? (
          <LoadingSkeleton rows={5} />
        ) : auditLogs.length === 0 ? (
          <EmptyState title="No Audit Records" description="No audit log entries found for this organization." />
        ) : (
          <DataTable<AuditRecord>
            rows={auditLogs}
            columns={auditColumns}
            rowKey={(r) => r.id}
            searchPlaceholder="Filter audit logs by actor, action, target, or status..."
            searchFilter={(r, q) =>
              [r.actor, r.action, r.target, r.status, r.details].some((v) => v?.toLowerCase().includes(q))
            }
          />
        )}
      </div>
    </div>
  );
}

export default SettingsPage;
