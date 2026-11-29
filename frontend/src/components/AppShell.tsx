import React, { useState } from 'react';
import { NavLink, useNavigate } from 'react-router-dom';
import {
  Activity,
  AlertTriangle,
  Archive,
  Bell,
  Building2,
  CheckCircle2,
  Cpu,
  Database,
  FileText,
  Flame,
  GitBranch,
  HardDrive,
  History,
  LayoutDashboard,
  LogOut,
  Menu,
  Network,
  RotateCcw,
  Settings,
  ShieldAlert,
  Users,
  X,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { StatusBadge } from './ui';

interface NavGroup {
  label: string;
  items: Array<{ to: string; label: string; icon: React.ReactNode }>;
}

const NAV_GROUPS: NavGroup[] = [
  {
    label: 'Platform',
    items: [
      { to: '/', label: 'Overview', icon: <LayoutDashboard size={15} /> },
      { to: '/organizations', label: 'Organizations', icon: <Building2 size={15} /> },
      { to: '/clusters', label: 'Clusters', icon: <Database size={15} /> },
      { to: '/topology', label: 'Topology', icon: <Network size={15} /> },
    ],
  },
  {
    label: 'Monitoring',
    items: [
      { to: '/nodes', label: 'Node Health', icon: <Cpu size={15} /> },
      { to: '/replication', label: 'Replication', icon: <GitBranch size={15} /> },
      { to: '/wal', label: 'WAL Intelligence', icon: <HardDrive size={15} /> },
      { to: '/alerts', label: 'Alerts & Events', icon: <Bell size={15} /> },
    ],
  },
  {
    label: 'Resilience & DR',
    items: [
      { to: '/failover', label: 'Failover', icon: <ShieldAlert size={15} /> },
      { to: '/backups', label: 'Backups', icon: <Archive size={15} /> },
      { to: '/pitr', label: 'Point-in-Time Recovery', icon: <RotateCcw size={15} /> },
      { to: '/recovery', label: 'Recovery Workflows', icon: <History size={15} /> },
      { to: '/consistency', label: 'Consistency', icon: <CheckCircle2 size={15} /> },
    ],
  },
  {
    label: 'Reliability & Admin',
    items: [
      { to: '/reliability', label: 'RTO / RPO Analytics', icon: <Activity size={15} /> },
      { to: '/chaos', label: 'Chaos Testing', icon: <Flame size={15} /> },
      { to: '/users', label: 'Users & Roles', icon: <Users size={15} /> },
      { to: '/settings', label: 'Settings & Audit', icon: <Settings size={15} /> },
    ],
  },
];

export const AppShell: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { user, organizations, activeOrgId, activeClusterId, switchOrg, setActiveClusterId, logout } =
    useAuth();
  const navigate = useNavigate();
  const [mobileOpen, setMobileOpen] = useState(false);

  const activeOrg = organizations.find((o) => o.id === activeOrgId);
  const effectiveRole = activeOrg?.role || user?.role || 'VIEWER';

  const handleLogout = async () => {
    await logout();
    navigate('/login');
  };

  return (
    <div className="app-shell">
      <aside className={`sidebar ${mobileOpen ? 'open' : ''}`}>
        <div className="sidebar-brand">
          <Database size={20} color="var(--accent-primary)" />
          <span>RecoverX</span>
          <button
            type="button"
            className="btn btn-ghost btn-sm mobile-menu-btn"
            style={{ marginLeft: 'auto' }}
            onClick={() => setMobileOpen(false)}
            aria-label="Close navigation"
          >
            <X size={16} />
          </button>
        </div>

        <nav className="sidebar-nav" aria-label="Primary navigation">
          {NAV_GROUPS.map((group) => (
            <div key={group.label}>
              <div className="nav-group-label">{group.label}</div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                {group.items.map((item) => (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.to === '/'}
                    onClick={() => setMobileOpen(false)}
                    className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
                  >
                    {item.icon}
                    <span>{item.label}</span>
                  </NavLink>
                ))}
              </div>
            </div>
          ))}
        </nav>

        <div style={{ padding: 12, borderTop: '1px solid var(--border-color)', fontSize: 12 }}>
          <a
            href="/api/docs"
            target="_blank"
            rel="noreferrer"
            className="nav-item"
            style={{ padding: '6px 8px' }}
          >
            <FileText size={14} />
            <span>OpenAPI Docs</span>
          </a>
        </div>
      </aside>

      <div className="app-main">
        <header className="topbar">
          <div className="topbar-left">
            <button
              type="button"
              className="btn btn-secondary btn-sm mobile-menu-btn"
              onClick={() => setMobileOpen(true)}
              aria-label="Open navigation"
            >
              <Menu size={16} />
            </button>

            {organizations.length > 0 && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>Org:</span>
                <select
                  aria-label="Active Organization"
                  className="select"
                  style={{ width: 'auto', minWidth: 160, padding: '5px 8px' }}
                  value={activeOrgId}
                  onChange={(e) => switchOrg(e.target.value)}
                >
                  {organizations.map((org) => (
                    <option key={org.id} value={org.id}>
                      {org.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>Cluster:</span>
              <input
                aria-label="Active Cluster Key"
                className="input mono"
                style={{ width: 160, padding: '5px 8px', fontSize: 12 }}
                value={activeClusterId}
                onChange={(e) => setActiveClusterId(e.target.value || 'recoverx-default')}
              />
            </div>
          </div>

          <div className="topbar-right">
            {user && (
              <>
                <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{user.email}</span>
                <StatusBadge status={effectiveRole} />
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => void handleLogout()}
                >
                  <LogOut size={14} />
                  Logout
                </button>
              </>
            )}
            {!user && (
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 12, color: 'var(--warning)' }}>
                <AlertTriangle size={14} /> Signed out
              </span>
            )}
          </div>
        </header>

        <main className="page-content">{children}</main>
      </div>
    </div>
  );
};
