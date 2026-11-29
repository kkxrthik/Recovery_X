import React, { useState } from 'react';
import { NavLink } from 'react-router-dom';

interface NavItem {
  to: string;
  label: string;
  icon: React.ReactNode;
}

export const Sidebar: React.FC = () => {
  const [mobileOpen, setMobileOpen] = useState(false);

  const navItems: NavItem[] = [
    {
      to: '/',
      label: 'Dashboard',
      icon: (
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <rect x="3" y="3" width="7" height="7" rx="1.5" />
          <rect x="14" y="3" width="7" height="7" rx="1.5" />
          <rect x="14" y="14" width="7" height="7" rx="1.5" />
          <rect x="3" y="14" width="7" height="7" rx="1.5" />
        </svg>
      ),
    },
    {
      to: '/health',
      label: 'System Health',
      icon: (
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <path d="M20.84 4.61a5.5 5.5 0 0 0-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 0 0-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 0 0 0-7.78z" />
        </svg>
      ),
    },
    {
      to: '/cluster',
      label: 'Cluster Topology',
      icon: (
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <rect x="2" y="2" width="20" height="8" rx="2" ry="2" />
          <rect x="2" y="14" width="20" height="8" rx="2" ry="2" />
          <line x1="6" y1="6" x2="6.01" y2="6" />
          <line x1="6" y1="18" x2="6.01" y2="18" />
        </svg>
      ),
    },
    {
      to: '/failover',
      label: 'Failover Orchestration',
      icon: (
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2" />
        </svg>
      ),
    },
  ];

  return (
    <>
      {/* Mobile Header Bar */}
      <div className="mobile-header">
        <div className="mobile-brand">
          <div className="logo-icon-small">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2">
              <ellipse cx="12" cy="5" rx="9" ry="3" />
              <path d="M21 12c0 1.66-4 3-9 3s-9-1.34-9-3" />
              <path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5" />
            </svg>
          </div>
          <span className="logo-title">Recover<span className="gradient-text">X</span></span>
        </div>
        <button
          className="mobile-toggle-btn"
          onClick={() => setMobileOpen(!mobileOpen)}
          aria-label="Toggle Navigation"
        >
          {mobileOpen ? (
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
              <line x1="18" y1="6" x2="6" y2="18" />
              <line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          ) : (
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
              <line x1="3" y1="12" x2="21" y2="12" />
              <line x1="3" y1="6" x2="21" y2="6" />
              <line x1="3" y1="18" x2="21" y2="18" />
            </svg>
          )}
        </button>
      </div>

      {/* Backdrop for Mobile */}
      {mobileOpen && (
        <div className="sidebar-backdrop" onClick={() => setMobileOpen(false)} />
      )}

      {/* Sidebar Navigation */}
      <aside className={`sidebar-container ${mobileOpen ? 'mobile-visible' : ''}`}>
        {/* Brand */}
        <div className="sidebar-brand">
          <div className="brand-logo-glow">
            <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
              <ellipse cx="12" cy="5" rx="9" ry="3" />
              <path d="M21 12c0 1.66-4 3-9 3s-9-1.34-9-3" />
              <path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5" />
            </svg>
          </div>
          <div className="brand-text">
            <h2>Recover<span className="gradient-text">X</span></h2>
            <span className="brand-tagline">Disaster Recovery</span>
          </div>
        </div>

        {/* Navigation Section */}
        <div className="nav-section-label">PLATFORM</div>
        <nav className="sidebar-nav">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === '/'}
              className={({ isActive }) =>
                `nav-link-item ${isActive ? 'active' : ''}`
              }
              onClick={() => setMobileOpen(false)}
            >
              <span className="nav-icon">{item.icon}</span>
              <span className="nav-label">{item.label}</span>
              <span className="nav-indicator" />
            </NavLink>
          ))}
        </nav>

        {/* Sidebar Footer */}
        <div className="sidebar-footer">
          <div className="sidebar-status-box">
            <div className="status-indicator-dot" />
            <div className="footer-meta">
              <div className="footer-title">Telemetry Agent</div>
              <div className="footer-subtitle">v0.1.0 • Connected</div>
            </div>
          </div>
        </div>
      </aside>

      <style>{`
        .sidebar-container {
          width: 260px;
          height: 100vh;
          position: sticky;
          top: 0;
          display: flex;
          flex-direction: column;
          background: rgba(14, 20, 34, 0.82);
          backdrop-filter: blur(20px);
          -webkit-backdrop-filter: blur(20px);
          border-right: 1px solid var(--border-color);
          padding: 24px 16px;
          z-index: 100;
          transition: transform 0.3s cubic-bezier(0.4, 0, 0.2, 1);
        }

        .sidebar-brand {
          display: flex;
          align-items: center;
          gap: 14px;
          padding: 8px 12px 24px 12px;
          border-bottom: 1px solid var(--border-color);
          margin-bottom: 24px;
        }

        .brand-logo-glow {
          width: 42px;
          height: 42px;
          border-radius: var(--radius-md);
          background: var(--accent-gradient);
          color: #ffffff;
          display: flex;
          align-items: center;
          justify-content: center;
          box-shadow: 0 4px 16px rgba(124, 58, 237, 0.4);
          flex-shrink: 0;
        }

        .brand-text h2 {
          font-size: 20px;
          font-weight: 700;
          letter-spacing: -0.03em;
          color: var(--text-primary);
          line-height: 1.1;
        }

        .brand-tagline {
          font-size: 11px;
          text-transform: uppercase;
          letter-spacing: 0.08em;
          color: var(--text-muted);
          font-weight: 500;
        }

        .nav-section-label {
          font-size: 11px;
          font-weight: 600;
          letter-spacing: 0.08em;
          color: var(--text-muted);
          padding: 0 14px 10px 14px;
        }

        .sidebar-nav {
          display: flex;
          flex-direction: column;
          gap: 6px;
          flex: 1;
        }

        .nav-link-item {
          display: flex;
          align-items: center;
          gap: 12px;
          padding: 11px 14px;
          border-radius: var(--radius-sm);
          color: var(--text-secondary);
          text-decoration: none;
          font-size: 14px;
          font-weight: 500;
          transition: var(--transition);
          position: relative;
          border: 1px solid transparent;
        }

        .nav-link-item:hover {
          color: var(--text-primary);
          background: rgba(255, 255, 255, 0.04);
        }

        .nav-link-item.active {
          color: #ffffff;
          background: linear-gradient(90deg, rgba(124, 58, 237, 0.22) 0%, rgba(6, 182, 212, 0.08) 100%);
          border-color: rgba(124, 58, 237, 0.35);
          box-shadow: 0 2px 14px rgba(124, 58, 237, 0.2);
        }

        .nav-icon {
          display: flex;
          align-items: center;
          justify-content: center;
          transition: transform 0.2s ease;
        }

        .nav-link-item:hover .nav-icon {
          transform: scale(1.08);
          color: var(--accent-cyan);
        }

        .nav-link-item.active .nav-icon {
          color: var(--accent-cyan);
        }

        .nav-label {
          flex: 1;
        }

        .nav-indicator {
          width: 5px;
          height: 18px;
          border-radius: 4px;
          background: var(--accent-cyan);
          opacity: 0;
          transition: opacity 0.2s ease;
        }

        .nav-link-item.active .nav-indicator {
          opacity: 1;
          box-shadow: 0 0 8px var(--accent-cyan);
        }

        .sidebar-footer {
          margin-top: auto;
          padding-top: 16px;
          border-top: 1px solid var(--border-color);
        }

        .sidebar-status-box {
          display: flex;
          align-items: center;
          gap: 12px;
          padding: 10px 14px;
          border-radius: var(--radius-sm);
          background: rgba(255, 255, 255, 0.03);
          border: 1px solid var(--border-color);
        }

        .status-indicator-dot {
          width: 8px;
          height: 8px;
          border-radius: 50%;
          background: var(--success);
          box-shadow: 0 0 8px var(--success);
          animation: pulseGlow 2s infinite ease-in-out;
          flex-shrink: 0;
        }

        .footer-title {
          font-size: 12px;
          font-weight: 600;
          color: var(--text-primary);
        }

        .footer-subtitle {
          font-size: 11px;
          color: var(--text-muted);
        }

        /* Mobile Header */
        .mobile-header {
          display: none;
          position: fixed;
          top: 0;
          left: 0;
          right: 0;
          height: 60px;
          background: rgba(10, 14, 26, 0.95);
          backdrop-filter: blur(16px);
          -webkit-backdrop-filter: blur(16px);
          border-bottom: 1px solid var(--border-color);
          padding: 0 20px;
          align-items: center;
          justify-content: space-between;
          z-index: 99;
        }

        .mobile-brand {
          display: flex;
          align-items: center;
          gap: 10px;
        }

        .logo-icon-small {
          width: 30px;
          height: 30px;
          border-radius: 8px;
          background: var(--accent-gradient);
          color: #ffffff;
          display: flex;
          align-items: center;
          justify-content: center;
        }

        .logo-title {
          font-size: 18px;
          font-weight: 700;
          color: var(--text-primary);
        }

        .mobile-toggle-btn {
          background: none;
          border: none;
          color: var(--text-primary);
          cursor: pointer;
          display: flex;
          align-items: center;
          justify-content: center;
          padding: 6px;
        }

        .sidebar-backdrop {
          display: none;
        }

        @media (max-width: 768px) {
          .mobile-header {
            display: flex;
          }

          .sidebar-container {
            position: fixed;
            top: 60px;
            left: 0;
            bottom: 0;
            height: calc(100vh - 60px);
            transform: translateX(-100%);
            box-shadow: 0 10px 30px rgba(0, 0, 0, 0.8);
          }

          .sidebar-container.mobile-visible {
            transform: translateX(0);
          }

          .sidebar-backdrop {
            display: block;
            position: fixed;
            top: 60px;
            left: 0;
            right: 0;
            bottom: 0;
            background: rgba(0, 0, 0, 0.65);
            backdrop-filter: blur(4px);
            z-index: 99;
          }
        }
      `}</style>
    </>
  );
};

export default Sidebar;
