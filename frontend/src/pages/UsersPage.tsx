import { useCallback, useEffect, useState } from 'react';
import { KeyRound, MailPlus, Shield, Trash2, UserPlus, Users } from 'lucide-react';
import { authApi, extractApiError, saasApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type { Invitation, OrgMember, Role, SessionInfo } from '../types';
import {
  DataTable,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { Column } from '../components/ui';

export function UsersPage() {
  const { organizations, activeOrgId, switchOrg, hasMinRole } = useAuth();
  const isAdmin = hasMinRole('ADMIN');

  const [members, setMembers] = useState<OrgMember[]>([]);
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string | null>(null);

  const [memberEmail, setMemberEmail] = useState('');
  const [memberRole, setMemberRole] = useState<Role>('OPERATOR');
  const [savingMember, setSavingMember] = useState(false);

  const [inviteEmail, setInviteEmail] = useState('');
  const [inviteRole, setInviteRole] = useState<Role>('VIEWER');
  const [sendingInvite, setSendingInvite] = useState(false);
  const [latestInvite, setLatestInvite] = useState<Invitation | null>(null);

  const load = useCallback(async () => {
    try {
      const [memList, sessList] = await Promise.all([
        activeOrgId ? saasApi.listMembers(activeOrgId) : Promise.resolve([]),
        authApi.listSessions(),
      ]);
      setMembers(memList);
      setSessions(sessList);
      setError(null);
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setLoading(false);
    }
  }, [activeOrgId]);

  useEffect(() => {
    setLoading(true);
    void load();
  }, [load]);

  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrgId || !memberEmail.trim()) return;
    setSavingMember(true);
    setActionMsg(null);
    try {
      await saasApi.addOrUpdateMember(activeOrgId, {
        email: memberEmail.trim(),
        role: memberRole,
      });
      setActionMsg(`Updated membership for ${memberEmail.trim()} (${memberRole}).`);
      setMemberEmail('');
      await load();
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setSavingMember(false);
    }
  };

  const handleCreateInvite = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrgId || !inviteEmail.trim()) return;
    setSendingInvite(true);
    setActionMsg(null);
    try {
      const inv = await saasApi.createInvitation(activeOrgId, {
        email: inviteEmail.trim(),
        role: inviteRole,
      });
      setLatestInvite(inv);
      setActionMsg(`Invitation created for ${inviteEmail.trim()}.`);
      setInviteEmail('');
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setSendingInvite(false);
    }
  };

  const handleRevokeSession = async (sessionId: string) => {
    try {
      await authApi.revokeSession(sessionId);
      setActionMsg(`Revoked session ${sessionId.slice(0, 8)}…`);
      await load();
    } catch (err) {
      setError(extractApiError(err));
    }
  };

  const memberColumns: Column<OrgMember>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (m) => <span style={{ fontWeight: 600 }}>{m.name || '—'}</span>,
    },
    {
      key: 'email',
      header: 'Email',
      render: (m) => m.email || m.user_id,
    },
    {
      key: 'role',
      header: 'Role',
      render: (m) => <StatusBadge status={m.role} label={m.role} />,
    },
    {
      key: 'created_at',
      header: 'Joined',
      render: (m) => (m.created_at ? new Date(m.created_at).toLocaleDateString() : '—'),
    },
  ];

  const sessionColumns: Column<SessionInfo>[] = [
    {
      key: 'id',
      header: 'Session ID',
      render: (s) => <code className="mono">{s.id.slice(0, 12)}…</code>,
    },
    {
      key: 'ip_address',
      header: 'IP Address',
      render: (s) => s.ip_address || '—',
    },
    {
      key: 'user_agent',
      header: 'User Agent',
      render: (s) => (
        <span style={{ maxWidth: 260, display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
          {s.user_agent || '—'}
        </span>
      ),
    },
    {
      key: 'status',
      header: 'Status',
      render: (s) => <StatusBadge status={s.revoked_at ? 'revoked' : 'active'} label={s.revoked_at ? 'revoked' : 'active'} />,
    },
    {
      key: 'expires_at',
      header: 'Expires',
      render: (s) => (s.expires_at ? new Date(s.expires_at).toLocaleString() : '—'),
    },
    {
      key: 'actions',
      header: 'Actions',
      render: (s) =>
        !s.revoked_at ? (
          <button
            type="button"
            className="btn btn-danger btn-sm"
            onClick={() => void handleRevokeSession(s.id)}
          >
            <Trash2 size={13} /> Revoke
          </button>
        ) : (
          '—'
        ),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Users, Roles &amp; Sessions"
        subtitle="Manage organization RBAC memberships, invitations, and active authentication sessions."
        actions={
          organizations.length > 0 ? (
            <select
              className="select"
              aria-label="Select organization"
              value={activeOrgId}
              onChange={(e) => switchOrg(e.target.value)}
            >
              {organizations.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name} ({o.role || 'MEMBER'})
                </option>
              ))}
            </select>
          ) : undefined
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}
      {actionMsg && (
        <div className="banner banner-info" role="status">
          <span>{actionMsg}</span>
        </div>
      )}

      <div className="grid grid-3">
        <StatCard label="Organization Members" value={members.length} icon={<Users size={18} />} />
        <StatCard
          label="Admins"
          value={members.filter((m) => m.role?.toUpperCase() === 'ADMIN').length}
          tone="info"
          icon={<Shield size={18} />}
        />
        <StatCard
          label="Active Sessions"
          value={sessions.filter((s) => !s.revoked_at).length}
          tone="success"
          icon={<KeyRound size={18} />}
        />
      </div>

      {isAdmin && activeOrgId && (
        <div className="grid grid-2">
          <form className="card" style={{ display: 'flex', flexDirection: 'column', gap: 12 }} onSubmit={(e) => void handleAddMember(e)}>
            <div className="card-header">
              <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <UserPlus size={16} /> Add / Update Member Role
              </h3>
            </div>
            <div className="field">
              <label className="field-label">User Email *</label>
              <input
                type="email"
                className="input"
                value={memberEmail}
                onChange={(e) => setMemberEmail(e.target.value)}
                placeholder="operator@example.com"
                required
              />
            </div>
            <div className="field">
              <label className="field-label">Role</label>
              <select className="select" value={memberRole} onChange={(e) => setMemberRole(e.target.value as Role)}>
                <option value="ADMIN">ADMIN</option>
                <option value="OPERATOR">OPERATOR</option>
                <option value="VIEWER">VIEWER</option>
              </select>
            </div>
            <div>
              <button type="submit" className="btn btn-primary" disabled={savingMember}>
                {savingMember ? 'Saving...' : 'Save Member'}
              </button>
            </div>
          </form>

          <form className="card" style={{ display: 'flex', flexDirection: 'column', gap: 12 }} onSubmit={(e) => void handleCreateInvite(e)}>
            <div className="card-header">
              <h3 className="card-title" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <MailPlus size={16} /> Create Invitation
              </h3>
            </div>
            <div className="field">
              <label className="field-label">Invitee Email *</label>
              <input
                type="email"
                className="input"
                value={inviteEmail}
                onChange={(e) => setInviteEmail(e.target.value)}
                placeholder="newuser@example.com"
                required
              />
            </div>
            <div className="field">
              <label className="field-label">Role</label>
              <select className="select" value={inviteRole} onChange={(e) => setInviteRole(e.target.value as Role)}>
                <option value="VIEWER">VIEWER</option>
                <option value="OPERATOR">OPERATOR</option>
                <option value="ADMIN">ADMIN</option>
              </select>
            </div>
            {latestInvite?.token && (
              <div className="banner banner-info">
                <span>
                  Invite Token: <code className="mono">{latestInvite.token}</code>
                </span>
              </div>
            )}
            <div>
              <button type="submit" className="btn btn-primary" disabled={sendingInvite}>
                {sendingInvite ? 'Creating...' : 'Create Invitation'}
              </button>
            </div>
          </form>
        </div>
      )}

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : (
        <>
          <div className="card">
            <div className="card-header">
              <h3 className="card-title">Organization Members</h3>
            </div>
            {members.length === 0 ? (
              <EmptyState title="No Members" description="Select an organization to view members." />
            ) : (
              <DataTable<OrgMember>
                rows={members}
                columns={memberColumns}
                rowKey={(m) => m.id}
                searchFilter={(m, q) =>
                  [m.name, m.email, m.role].some((v) => v?.toLowerCase().includes(q))
                }
              />
            )}
          </div>

          <div className="card">
            <div className="card-header">
              <h3 className="card-title">Your Authentication Sessions</h3>
            </div>
            {sessions.length === 0 ? (
              <EmptyState title="No Sessions" description="No active sessions found." />
            ) : (
              <DataTable<SessionInfo>
                rows={sessions}
                columns={sessionColumns}
                rowKey={(s) => s.id}
              />
            )}
          </div>
        </>
      )}
    </div>
  );
}

export default UsersPage;
