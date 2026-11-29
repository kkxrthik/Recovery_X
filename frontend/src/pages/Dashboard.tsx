import React, { useState, useEffect } from 'react';
import { useHealth } from '../hooks/useHealth';
import { MetricCard } from '../components/MetricCard';
import { StatusBadge } from '../components/StatusBadge';

export const Dashboard: React.FC = () => {
  const { data: health, loading, error, lastChecked, refresh } = useHealth();
  const [currentTime, setCurrentTime] = useState<string>(new Date().toLocaleTimeString());

  useEffect(() => {
    const timer = setInterval(() => {
      setCurrentTime(new Date().toLocaleTimeString());
    }, 1000);
    return () => clearInterval(timer);
  }, []);

  const formatLastChecked = (date: Date | null) => {
    if (!date) return 'Never';
    return date.toLocaleTimeString();
  };

  return (
    <div className="animate-slide-up flex flex-col gap-6" style={{ width: '100%' }}>
      {/* Top Header */}
      <div className="flex items-center justify-between flex-wrap gap-4">
        <div>
          <h1 style={{ fontSize: '28px', fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text-primary)' }}>
            RecoverX Dashboard
          </h1>
          <p style={{ color: 'var(--text-secondary)', fontSize: '14px', marginTop: '4px' }}>
            Mission-critical PostgreSQL failover and telemetry overview
          </p>
        </div>

        <div className="flex items-center gap-3">
          <div
            className="glass-card"
            style={{
              padding: '6px 14px',
              display: 'flex',
              alignItems: 'center',
              gap: '9px',
              fontSize: '13px',
              color: 'var(--text-secondary)',
            }}
          >
            <span
              style={{
                width: '8px',
                height: '8px',
                borderRadius: '50%',
                backgroundColor: 'var(--accent-cyan)',
                boxShadow: '0 0 10px var(--accent-cyan)',
                animation: 'pulseGlow 2s infinite ease-in-out',
              }}
            />
            <span style={{ fontFamily: 'monospace', fontWeight: 600, color: 'var(--text-primary)' }}>
              {currentTime}
            </span>
          </div>

          <button
            onClick={refresh}
            className="btn"
            title="Refresh Status"
            style={{ padding: '7px 14px', fontSize: '13px' }}
          >
            <svg
              width="15"
              height="15"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              className={loading ? 'spin-slow' : ''}
            >
              <path d="M21.5 2v6h-6M21.34 15.57a10 10 0 1 1-.57-8.38l5.67-5.67" />
            </svg>
            Refresh
          </button>
        </div>
      </div>

      {/* Hero Banner */}
      <div
        className="glass-card"
        style={{
          padding: '28px 32px',
          background: 'linear-gradient(135deg, rgba(124, 58, 237, 0.18) 0%, rgba(6, 182, 212, 0.12) 100%)',
          borderColor: 'rgba(124, 58, 237, 0.28)',
          position: 'relative',
        }}
      >
        <div style={{ position: 'relative', zIndex: 2, maxWidth: '780px' }}>
          <div
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: '8px',
              padding: '4px 12px',
              borderRadius: '9999px',
              backgroundColor: 'rgba(255, 255, 255, 0.08)',
              border: '1px solid rgba(255, 255, 255, 0.12)',
              fontSize: '12px',
              fontWeight: 600,
              color: 'var(--accent-cyan)',
              marginBottom: '14px',
              textTransform: 'uppercase',
              letterSpacing: '0.06em',
            }}
          >
            Enterprise High Availability
          </div>
          <h2 style={{ fontSize: '24px', fontWeight: 700, marginBottom: '8px', letterSpacing: '-0.01em' }}>
            Automated Database Resilience & Instant Failover
          </h2>
          <p style={{ color: 'var(--text-secondary)', fontSize: '14.5px', lineHeight: 1.6 }}>
            RecoverX continuously validates replica synchronization, heartbeat liveness, and database replication pipelines. 
            Zero data loss orchestration guarantees high durability across all cluster nodes.
          </p>
        </div>

        {/* Ambient Decorative Graphic */}
        <div
          style={{
            position: 'absolute',
            right: '24px',
            top: '50%',
            transform: 'translateY(-50%)',
            opacity: 0.15,
            pointerEvents: 'none',
          }}
        >
          <svg width="220" height="220" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1">
            <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2" />
          </svg>
        </div>
      </div>

      {/* 4 Metric Cards Grid */}
      {loading && !health ? (
        <div className="metrics-grid">
          {[1, 2, 3, 4].map((i) => (
            <div key={i} className="glass-card skeleton" style={{ height: '138px' }} />
          ))}
        </div>
      ) : (
        <div className="metrics-grid">
          <MetricCard
            title="API Status"
            value={error ? 'Down' : health?.status === 'ok' ? 'Operational' : (health?.status || 'Unknown')}
            subtitle={error ? 'Failed to connect to backend' : 'Backend REST gateway responsive'}
            accentColor={error ? 'var(--error)' : health?.status === 'ok' ? 'var(--success)' : 'var(--warning)'}
            icon={
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                <path d="M22 12h-4l-3 9L9 3l-3 9H2" />
              </svg>
            }
          />

          <MetricCard
            title="Database"
            value={health?.db === 'connected' ? 'Connected' : (health?.db || 'Unreachable')}
            subtitle={health?.db === 'connected' ? 'Primary PostgreSQL pool healthy' : 'Connection pool offline'}
            accentColor={health?.db === 'connected' ? 'var(--accent-cyan)' : 'var(--error)'}
            icon={
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                <ellipse cx="12" cy="5" rx="9" ry="3" />
                <path d="M21 12c0 1.66-4 3-9 3s-9-1.34-9-3" />
                <path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5" />
              </svg>
            }
          />

          <MetricCard
            title="Version"
            value={health?.version || 'v0.1.0'}
            subtitle="Current control plane release"
            accentColor="var(--accent-purple)"
            icon={
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                <path d="M16 16v1a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h11a2 2 0 0 1 2 2v1" />
                <path d="M18 8h4a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-4" />
                <circle cx="8" cy="12" r="2" />
              </svg>
            }
          />

          <MetricCard
            title="Cluster Nodes"
            value="—"
            subtitle="Topology discovery in progress"
            accentColor="#e2e8f0"
            icon={
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                <circle cx="12" cy="12" r="3" />
                <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z" />
              </svg>
            }
          />
        </div>
      )}

      {/* Live Health Status Panel */}
      <div className="glass-card" style={{ padding: '26px 28px' }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '20px', flexWrap: 'wrap', gap: '12px' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
            <span
              style={{
                width: '10px',
                height: '10px',
                borderRadius: '50%',
                backgroundColor: error ? 'var(--error)' : 'var(--success)',
                boxShadow: error ? 'var(--error-glow)' : 'var(--success-glow)',
                animation: 'pulseGlow 1.8s infinite ease-in-out',
              }}
            />
            <h3 style={{ fontSize: '17px', fontWeight: 600, color: 'var(--text-primary)' }}>
              Live Telemetry & Diagnostics
            </h3>
            <span
              style={{
                fontSize: '11px',
                padding: '2px 8px',
                borderRadius: '6px',
                backgroundColor: 'rgba(255, 255, 255, 0.08)',
                color: 'var(--accent-cyan)',
                fontWeight: 600,
              }}
            >
              5s POLLING
            </span>
          </div>

          <div style={{ fontSize: '13px', color: 'var(--text-muted)' }}>
            Last checked: <strong style={{ color: 'var(--text-secondary)' }}>{formatLastChecked(lastChecked)}</strong>
          </div>
        </div>

        {error ? (
          <div
            style={{
              padding: '16px 20px',
              borderRadius: 'var(--radius-sm)',
              backgroundColor: 'rgba(239, 68, 68, 0.1)',
              border: '1px solid rgba(239, 68, 68, 0.25)',
              color: '#fca5a5',
              fontSize: '14px',
              display: 'flex',
              alignItems: 'center',
              gap: '12px',
            }}
          >
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
              <circle cx="12" cy="12" r="10" />
              <line x1="12" y1="8" x2="12" y2="12" />
              <line x1="12" y1="16" x2="12.01" y2="16" />
            </svg>
            <span>Telemetry endpoint unreachable. Check backend connectivity at <code>http://localhost:8080/api/v1/health</code>.</span>
          </div>
        ) : (
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))',
              gap: '16px',
            }}
          >
            <div
              style={{
                padding: '16px 20px',
                borderRadius: 'var(--radius-sm)',
                backgroundColor: 'rgba(255, 255, 255, 0.02)',
                border: '1px solid var(--border-color)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
              }}
            >
              <div>
                <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginBottom: '4px' }}>Control Plane API</div>
                <div style={{ fontSize: '15px', fontWeight: 600 }}>Health Check</div>
              </div>
              <StatusBadge status={health?.status || 'unknown'} />
            </div>

            <div
              style={{
                padding: '16px 20px',
                borderRadius: 'var(--radius-sm)',
                backgroundColor: 'rgba(255, 255, 255, 0.02)',
                border: '1px solid var(--border-color)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
              }}
            >
              <div>
                <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginBottom: '4px' }}>Database Connection</div>
                <div style={{ fontSize: '15px', fontWeight: 600 }}>PostgreSQL Driver</div>
              </div>
              <StatusBadge status={health?.db || 'unknown'} />
            </div>

            <div
              style={{
                padding: '16px 20px',
                borderRadius: 'var(--radius-sm)',
                backgroundColor: 'rgba(255, 255, 255, 0.02)',
                border: '1px solid var(--border-color)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
              }}
            >
              <div>
                <div style={{ fontSize: '12.5px', color: 'var(--text-muted)', marginBottom: '4px' }}>Automated Failover Agent</div>
                <div style={{ fontSize: '15px', fontWeight: 600 }}>Watcher Loop</div>
              </div>
              <StatusBadge status="ok" label="Active" />
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

export default Dashboard;
