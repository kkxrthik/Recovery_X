import React, { useCallback, useState } from 'react';
import { Building2, FolderPlus, KeyRound, Plus } from 'lucide-react';
import { extractApiError, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { usePolling } from '../hooks/usePolling';
import { DataTable, ErrorBanner, LoadingSkeleton, PageHeader, StatusBadge } from '../components/ui';
import type { Project } from '../types';

export const OrganizationsPage: React.FC = () => {
  const { organizations, activeOrgId, switchOrg, refreshSession, hasMinRole } = useAuth();
  const isAdmin = hasMinRole('ADMIN');

  const [orgName, setOrgName] = useState('');
  const [orgSlug, setOrgSlug] = useState('');
  const [projName, setProjName] = useState('');
  const [projSlug, setProjSlug] = useState('');
  const [projDesc, setProjDesc] = useState('');
  const [inviteToken, setInviteToken] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);
  const [actionErr, setActionErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const fetchProjects = useCallback(async () => {
    if (!activeOrgId) return [] as Project[];
    return saasApi.listProjects(activeOrgId);
  }, [activeOrgId]);

  const { data: projects, loading, error, refresh, lastUpdated, refreshing } = usePolling(
    fetchProjects,
    20000,
    Boolean(activeOrgId)
  );

  const handleCreateOrg = async (e: React.FormEvent) => {
    e.preventDefault();
    setActionErr(null);
    setFeedback(null);
    setBusy(true);
    try {
      const org = await saasApi.createOrganization({ name: orgName.trim(), slug: orgSlug.trim() });
      setOrgName('');
      setOrgSlug('');
      switchOrg(org.id);
      await refreshSession();
      setFeedback(`Organization "${org.name}" created and selected.`);
    } catch (err) {
      setActionErr(extractApiError(err, 'Failed to create organization'));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrgId) return;
    setActionErr(null);
    setFeedback(null);
    setBusy(true);
    try {
      const p = await saasApi.createProject(activeOrgId, {
        name: projName.trim(),
        slug: projSlug.trim(),
        description: projDesc.trim(),
      });
      setProjName('');
      setProjSlug('');
      setProjDesc('');
      await refresh();
      setFeedback(`Project "${p.name}" created.`);
    } catch (err) {
      setActionErr(extractApiError(err, 'Failed to create project'));
    } finally {
      setBusy(false);
    }
  };

  const handleAcceptInvite = async (e: React.FormEvent) => {
    e.preventDefault();
    setActionErr(null);
    setFeedback(null);
    setBusy(true);
    try {
      await saasApi.acceptInvitation(inviteToken.trim());
      setInviteToken('');
      await refreshSession();
      setFeedback('Invitation accepted. Organization list refreshed.');
    } catch (err) {
      setActionErr(extractApiError(err, 'Failed to accept invitation'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <PageHeader
        title="Organizations & Projects"
        subtitle="Manage multi-tenant workspaces, projects, and organization isolation"
        lastUpdated={lastUpdated}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
      />

      {error && <ErrorBanner message={error} onRetry={() => void refresh()} />}
      {actionErr && <ErrorBanner message={actionErr} />}
      {feedback && <div className="banner banner-success">{feedback}</div>}

      <div className="grid-2">
        <div className="card">
          <div className="card-header">
            <span className="card-title">Your Organizations ({organizations.length})</span>
            <Building2 size={16} color="var(--text-muted)" />
          </div>
          <DataTable
            rows={organizations}
            rowKey={(o) => o.id}
            emptyTitle="No organizations"
            columns={[
              {
                key: 'name',
                header: 'Organization',
                render: (o) => (
                  <div>
                    <div style={{ fontWeight: 600 }}>{o.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {o.slug}
                    </div>
                  </div>
                ),
              },
              { key: 'role', header: 'Role', render: (o) => <StatusBadge status={o.role || 'VIEWER'} /> },
              {
                key: 'action',
                header: 'Workspace',
                render: (o) =>
                  o.id === activeOrgId ? (
                    <StatusBadge status="active" label="Selected" />
                  ) : (
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => switchOrg(o.id)}
                    >
                      Switch
                    </button>
                  ),
              },
            ]}
          />
        </div>

        <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div className="card-header" style={{ marginBottom: 0 }}>
            <span className="card-title">Create Organization</span>
            <Plus size={16} color="var(--text-muted)" />
          </div>
          <form onSubmit={(e) => void handleCreateOrg(e)} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="field">
              <label className="field-label">Organization Name</label>
              <input
                className="input"
                required
                value={orgName}
                onChange={(e) => setOrgName(e.target.value)}
                placeholder="Acme Database Ops"
              />
            </div>
            <div className="field">
              <label className="field-label">Slug</label>
              <input
                className="input mono"
                required
                value={orgSlug}
                onChange={(e) => setOrgSlug(e.target.value)}
                placeholder="acme-db-ops"
              />
            </div>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              Create Organization
            </button>
          </form>

          <hr style={{ border: 'none', borderTop: '1px solid var(--border-color)' }} />

          <div className="card-header" style={{ marginBottom: 0 }}>
            <span className="card-title">Accept Invitation Token</span>
            <KeyRound size={16} color="var(--text-muted)" />
          </div>
          <form onSubmit={(e) => void handleAcceptInvite(e)} style={{ display: 'flex', gap: 8 }}>
            <input
              className="input mono"
              required
              value={inviteToken}
              onChange={(e) => setInviteToken(e.target.value)}
              placeholder="Paste invitation token..."
            />
            <button type="submit" className="btn btn-secondary" disabled={busy}>
              Accept
            </button>
          </form>
        </div>
      </div>

      <div className="grid-2">
        <div className="card">
          <div className="card-header">
            <span className="card-title">Projects in Active Organization</span>
          </div>
          {loading ? (
            <LoadingSkeleton rows={3} />
          ) : (
            <DataTable
              rows={projects || []}
              rowKey={(p) => p.id}
              emptyTitle="No projects in this organization"
              emptyDescription="Create a project to group managed PostgreSQL clusters."
              columns={[
                {
                  key: 'name',
                  header: 'Project',
                  render: (p) => (
                    <div>
                      <div style={{ fontWeight: 600 }}>{p.name}</div>
                      <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                        {p.slug}
                      </div>
                    </div>
                  ),
                },
                { key: 'desc', header: 'Description', render: (p) => p.description || '—' },
                {
                  key: 'created',
                  header: 'Created',
                  render: (p) => new Date(p.created_at).toLocaleDateString(),
                },
              ]}
            />
          )}
        </div>

        <div className="card">
          <div className="card-header">
            <span className="card-title">Create Project</span>
            <FolderPlus size={16} color="var(--text-muted)" />
          </div>
          {!isAdmin ? (
            <div className="banner banner-info">
              Only organization ADMIN users can create new projects.
            </div>
          ) : (
            <form onSubmit={(e) => void handleCreateProject(e)} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="field">
                <label className="field-label">Project Name</label>
                <input
                  className="input"
                  required
                  value={projName}
                  onChange={(e) => setProjName(e.target.value)}
                  placeholder="Core Payments DB"
                />
              </div>
              <div className="field">
                <label className="field-label">Project Slug</label>
                <input
                  className="input mono"
                  required
                  value={projSlug}
                  onChange={(e) => setProjSlug(e.target.value)}
                  placeholder="core-payments"
                />
              </div>
              <div className="field">
                <label className="field-label">Description</label>
                <input
                  className="input"
                  value={projDesc}
                  onChange={(e) => setProjDesc(e.target.value)}
                  placeholder="Primary production PostgreSQL fleet"
                />
              </div>
              <button type="submit" className="btn btn-primary" disabled={busy || !activeOrgId}>
                Create Project
              </button>
            </form>
          )}
        </div>
      </div>
    </div>
  );
};
