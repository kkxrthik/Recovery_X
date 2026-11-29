import React, { useCallback, useState } from 'react';
import { Database, Lock, Plus, Server } from 'lucide-react';
import { extractApiError, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { usePolling } from '../hooks/usePolling';
import { DataTable, ErrorBanner, LoadingSkeleton, PageHeader, StatusBadge } from '../components/ui';
import type { ManagedCluster, ManagedNode, Project } from '../types';

export const ClustersPage: React.FC = () => {
  const { activeOrgId, activeClusterId, setActiveClusterId, hasMinRole } = useAuth();
  const isAdmin = hasMinRole('ADMIN');

  const [selectedCluster, setSelectedCluster] = useState<string>(activeClusterId);
  const [clusterKey, setClusterKey] = useState('');
  const [clusterName, setClusterName] = useState('');
  const [projectId, setProjectId] = useState('');
  const [stanza, setStanza] = useState('recoverx');
  const [env, setEnv] = useState('production');

  const [nodeKey, setNodeKey] = useState('');
  const [nodeHost, setNodeHost] = useState('');
  const [nodePort, setNodePort] = useState('5432');
  const [nodeRole, setNodeRole] = useState<'primary' | 'replica'>('replica');
  const [dbUser, setDbUser] = useState('recoverx');
  const [dbPass, setDbPass] = useState('');

  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const [errMsg, setErrMsg] = useState<string | null>(null);

  const fetchData = useCallback(async () => {
    const [clusters, projects, nodes] = await Promise.all([
      saasApi.listManagedClusters(activeOrgId || undefined),
      activeOrgId ? saasApi.listProjects(activeOrgId).catch(() => [] as Project[]) : Promise.resolve([] as Project[]),
      selectedCluster ? saasApi.listManagedNodes(selectedCluster).catch(() => [] as ManagedNode[]) : Promise.resolve([] as ManagedNode[]),
    ]);
    return { clusters, projects, nodes };
  }, [activeOrgId, selectedCluster]);

  const { data, loading, refreshing, error, lastUpdated, refresh } = usePolling(fetchData, 15000);

  const handleRegisterCluster = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrgId) return;
    setErrMsg(null);
    setMsg(null);
    setBusy(true);
    try {
      const targetProject = projectId || data?.projects[0]?.id || '';
      const created = await saasApi.registerCluster(activeOrgId, {
        project_id: targetProject,
        cluster_key: clusterKey.trim(),
        name: clusterName.trim() || clusterKey.trim(),
        stanza: stanza.trim() || 'recoverx',
        environment: env,
      });
      setClusterKey('');
      setClusterName('');
      setSelectedCluster(created.cluster_key);
      setActiveClusterId(created.cluster_key);
      await refresh();
      setMsg(`Cluster "${created.cluster_key}" registered.`);
    } catch (err) {
      setErrMsg(extractApiError(err, 'Failed to register cluster'));
    } finally {
      setBusy(false);
    }
  };

  const handleRegisterNode = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg(null);
    setMsg(null);
    setBusy(true);
    try {
      const node = await saasApi.registerNode(selectedCluster, {
        node_key: nodeKey.trim(),
        name: nodeKey.trim(),
        role: nodeRole,
        host: nodeHost.trim(),
        port: Number(nodePort) || 5432,
        db_user: dbUser.trim() || 'recoverx',
        password: dbPass || undefined,
      });
      setNodeKey('');
      setNodeHost('');
      setDbPass('');
      await refresh();
      setMsg(`Node "${node.node_key}" registered (credentials encrypted: ${node.has_credentials ? 'yes' : 'no'}).`);
    } catch (err) {
      setErrMsg(extractApiError(err, 'Failed to register node'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Cluster Management"
        subtitle="Register managed PostgreSQL clusters and nodes with AES-256-GCM encrypted credentials"
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}
      {errMsg && <ErrorBanner message={errMsg} />}
      {msg && <div className="banner banner-success">{msg}</div>}

      <div className="card">
        <div className="card-header">
          <span className="card-title">Managed Clusters ({data?.clusters.length ?? 0})</span>
          <Database size={16} color="var(--text-muted)" />
        </div>
        {loading && !data ? (
          <LoadingSkeleton rows={3} />
        ) : (
          <DataTable<ManagedCluster>
            rows={data?.clusters || []}
            rowKey={(c) => c.id}
            searchPlaceholder="Search clusters..."
            searchFilter={(c, q) =>
              c.cluster_key.toLowerCase().includes(q) || c.name.toLowerCase().includes(q)
            }
            columns={[
              {
                key: 'name',
                header: 'Cluster',
                render: (c) => (
                  <div>
                    <div style={{ fontWeight: 600 }}>{c.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {c.cluster_key}
                    </div>
                  </div>
                ),
              },
              { key: 'env', header: 'Environment', render: (c) => <StatusBadge status={c.environment} /> },
              { key: 'stanza', header: 'Stanza', render: (c) => <code className="mono">{c.stanza}</code> },
              { key: 'status', header: 'Status', render: (c) => <StatusBadge status={c.status} /> },
              {
                key: 'select',
                header: 'Action',
                render: (c) => (
                  <button
                    type="button"
                    className={`btn btn-sm ${selectedCluster === c.cluster_key ? 'btn-primary' : 'btn-secondary'}`}
                    onClick={() => {
                      setSelectedCluster(c.cluster_key);
                      setActiveClusterId(c.cluster_key);
                    }}
                  >
                    {selectedCluster === c.cluster_key ? 'Selected' : 'Inspect'}
                  </button>
                ),
              },
            ]}
          />
        )}
      </div>

      <div className="card">
        <div className="card-header">
          <span className="card-title">Registered Nodes — {selectedCluster}</span>
          <Server size={16} color="var(--text-muted)" />
        </div>
        <DataTable<ManagedNode>
          rows={data?.nodes || []}
          rowKey={(n) => n.id}
          emptyTitle="No managed nodes registered for this cluster"
          columns={[
            {
              key: 'node',
              header: 'Node',
              render: (n) => (
                <div>
                  <div style={{ fontWeight: 600 }}>{n.name}</div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>{n.node_key}</div>
                </div>
              ),
            },
            { key: 'role', header: 'Role', render: (n) => <StatusBadge status={n.role} /> },
            { key: 'endpoint', header: 'Endpoint', render: (n) => <code className="mono">{n.host}:{n.port}</code> },
            { key: 'status', header: 'Status', render: (n) => <StatusBadge status={n.status} /> },
            {
              key: 'creds',
              header: 'Credentials',
              render: (n) => (
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 12 }}>
                  <Lock size={12} color={n.has_credentials ? 'var(--success)' : 'var(--text-muted)'} />
                  {n.has_credentials ? 'Encrypted (AES-GCM)' : 'None'}
                </span>
              ),
            },
          ]}
        />
      </div>

      {isAdmin ? (
        <div className="grid-2">
          <div className="card">
            <div className="card-header">
              <span className="card-title">Register Cluster</span>
              <Plus size={16} color="var(--text-muted)" />
            </div>
            <form onSubmit={(e) => void handleRegisterCluster(e)} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="field">
                <label className="field-label">Project</label>
                <select className="select" value={projectId || data?.projects[0]?.id || ''} onChange={(e) => setProjectId(e.target.value)}>
                  {(data?.projects || []).map((p) => (
                    <option key={p.id} value={p.id}>{p.name} ({p.slug})</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label className="field-label">Cluster Key</label>
                <input className="input mono" required value={clusterKey} onChange={(e) => setClusterKey(e.target.value)} placeholder="prod-orders-pg" />
              </div>
              <div className="field">
                <label className="field-label">Display Name</label>
                <input className="input" value={clusterName} onChange={(e) => setClusterName(e.target.value)} placeholder="Production Orders Cluster" />
              </div>
              <div className="grid-2">
                <div className="field">
                  <label className="field-label">pgBackRest Stanza</label>
                  <input className="input mono" value={stanza} onChange={(e) => setStanza(e.target.value)} />
                </div>
                <div className="field">
                  <label className="field-label">Environment</label>
                  <select className="select" value={env} onChange={(e) => setEnv(e.target.value)}>
                    <option value="production">production</option>
                    <option value="staging">staging</option>
                    <option value="development">development</option>
                  </select>
                </div>
              </div>
              <button type="submit" className="btn btn-primary" disabled={busy || !activeOrgId || !(data?.projects.length)}>
                Register Cluster
              </button>
            </form>
          </div>

          <div className="card">
            <div className="card-header">
              <span className="card-title">Register Node into {selectedCluster}</span>
              <Plus size={16} color="var(--text-muted)" />
            </div>
            <form onSubmit={(e) => void handleRegisterNode(e)} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="grid-2">
                <div className="field">
                  <label className="field-label">Node Key</label>
                  <input className="input mono" required value={nodeKey} onChange={(e) => setNodeKey(e.target.value)} placeholder="pg-replica-3" />
                </div>
                <div className="field">
                  <label className="field-label">Role</label>
                  <select className="select" value={nodeRole} onChange={(e) => setNodeRole(e.target.value as 'primary' | 'replica')}>
                    <option value="primary">primary</option>
                    <option value="replica">replica</option>
                  </select>
                </div>
              </div>
              <div className="grid-2">
                <div className="field">
                  <label className="field-label">Host / IP</label>
                  <input className="input mono" required value={nodeHost} onChange={(e) => setNodeHost(e.target.value)} placeholder="10.0.1.25" />
                </div>
                <div className="field">
                  <label className="field-label">Port</label>
                  <input className="input mono" type="number" value={nodePort} onChange={(e) => setNodePort(e.target.value)} />
                </div>
              </div>
              <div className="grid-2">
                <div className="field">
                  <label className="field-label">DB User</label>
                  <input className="input mono" value={dbUser} onChange={(e) => setDbUser(e.target.value)} />
                </div>
                <div className="field">
                  <label className="field-label">DB Password (encrypted at rest)</label>
                  <input className="input" type="password" value={dbPass} onChange={(e) => setDbPass(e.target.value)} placeholder="Optional" />
                </div>
              </div>
              <button type="submit" className="btn btn-primary" disabled={busy}>
                Register Node
              </button>
            </form>
          </div>
        </div>
      ) : (
        <div className="banner banner-info">
          Registering clusters or nodes requires organization ADMIN role.
        </div>
      )}
    </div>
  );
};
