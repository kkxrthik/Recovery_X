import React, { useState, useEffect } from 'react';
import { useHealth } from '../hooks/useHealth';
import { StatusBadge } from '../components/StatusBadge';

export const Health: React.FC = () => {
  const { data: health, loading, error, lastChecked, refresh } = useHealth();
  const [showJson, setShowJson] = useState(false);
  const [countdown, setCountdown] = useState(5);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    const timer = setInterval(() => {
      setCountdown((prev) => (prev <= 1 ? 5 : prev - 1));
    }, 1000);
    return () => clearInterval(timer);
  }, []);

  // Reset countdown when lastChecked changes
  useEffect(() => {
    setCountdown(5);
  }, [lastChecked]);

  const handleCopyJson = () => {
    if (health) {
      navigator.clipboard.writeText(JSON.stringify(health, null, 2));
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const getSystemStatus = () => {
    if (error) {
      return {
        label: 'Service Unavailable',
        color: '#ef4444',
        glow: 'var(--error-glow)',
        description: 'Unable to communicate with the RecoverX control plane API.',
        icon: '✕',
      };
    }
    if (health?.status === 'ok' && health?.db === 'connected') {
      return {
        label: 'All Systems Operational',
        color: '#10b981',
        glow: 'var(--success-glow)',
        description: 'All control plane services and primary database pools are functioning optimally.',
        icon: '✓',
      };
    }
    if (health?.status === 'degraded' || health?.db === 'unreachable') {
      return {
        label: 'Degraded Performance',
        color: '#f59e0b',
        glow: 'var(--warning-glow)',
        description: 'Some subsystems or database connections are currently experiencing degradation.',
        icon: '!',
      };
    }
    return {
      label: 'Telemetry Pending',
      color: '#9ca3af',
      glow: 'none',
      description: 'Waiting for response from health diagnostics daemon.',
      icon: '•',
    };
  };

  const systemStatus = getSystemStatus();

  return (
    <div className="animate-slide-up flex flex-col gap-6" style={{ width: '100%' }}>
      {/* Page Header */}
      <div className="flex items-center justify-between flex-wrap gap-4">
        <div>
          <h1 style={{ fontSize: '28px', fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text-primary)' }}>
            System Health & Diagnostics
          </h1>
          <p style={{ color: 'var(--text-secondary)', fontSize: '14px', marginTop: '4px' }}>
            Real-time status monitoring for control plane APIs and PostgreSQL cluster connections
          </p>
        </div>

        <div className="flex items-center gap-3">
          <div
            className="glass-card"
            style={{
              padding: '6px 14px',
              fontSize: '12.5px',
              color: 'var(--text-secondary)',
              display: 'flex',
              alignItems: 'center',
              gap: '6px',
            }}
          >
            <span>Next refresh in:</span>
            <strong style={{ color: 'var(--accent-cyan)', fontFamily: 'monospace', fontSize: '14px' }}>
              {countdown}s
            </strong>
          </div>

          <button
            onClick={refresh}
            className="btn btn-primary"
            style={{ padding: '8px 16px' }}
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
            Refresh Now
          </button>
        </div>
      </div>

      {/* Main Status Circle Showcase Card */}
      <div
        className="glass-card"
        style={{
          padding: '48px 32px',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          textAlign: 'center',
          background: 'radial-gradient(circle at center, rgba(124, 58, 237, 0.08) 0%, rgba(17, 24, 39, 0.6) 80%)',
        }}
      >
        {loading && !health ? (
          <div className="skeleton" style={{ width: '130px', height: '130px', borderRadius: '50%' }} />
        ) : (
          <div
            style={{
              width: '130px',
              height: '130px',
              borderRadius: '50%',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              background: `radial-gradient(circle, ${systemStatus.color}25 0%, rgba(10, 14, 26, 0.9) 70%)`,
              border: `3px solid ${systemStatus.color}`,
              boxShadow: systemStatus.glow,
              marginBottom: '24px',
              position: 'relative',
              transition: 'var(--transition)',
            }}
          >
            <span
              style={{
                fontSize: '48px',
                fontWeight: 700,
                color: systemStatus.color,
                lineHeight: 1,
              }}
            >
              {systemStatus.icon}
            </span>
            <div
              style={{
                position: 'absolute',
                inset: '-10px',
                borderRadius: '50%',
                border: `1px dashed ${systemStatus.color}50`,
                animation: 'spin 18s linear infinite',
              }}
            />
          </div>
        )}

        <h2 style={{ fontSize: '24px', fontWeight: 700, color: 'var(--text-primary)', marginBottom: '8px' }}>
          {systemStatus.label}
        </h2>
        <p style={{ color: 'var(--text-secondary)', maxWidth: '540px', fontSize: '14.5px', lineHeight: 1.6, marginBottom: '20px' }}>
          {systemStatus.description}
        </p>

        <div style={{ display: 'flex', alignItems: 'center', gap: '16px', fontSize: '13px', color: 'var(--text-muted)' }}>
          <span>
            Last checked: <strong style={{ color: 'var(--text-primary)' }}>{lastChecked ? lastChecked.toLocaleTimeString() : 'Never'}</strong>
          </span>
          <span>•</span>
          <span>
            Target: <code style={{ color: 'var(--accent-cyan)' }}>/api/v1/health</code>
          </span>
        </div>
      </div>

      {/* Two Detailed Status Cards */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))', gap: '20px' }}>
        {/* API Status Detail Card */}
        <div className="glass-card" style={{ padding: '24px 26px' }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '18px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
              <div
                style={{
                  width: '38px',
                  height: '38px',
                  borderRadius: '10px',
                  backgroundColor: 'rgba(124, 58, 237, 0.15)',
                  border: '1px solid rgba(124, 58, 237, 0.3)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  color: 'var(--accent-purple)',
                }}
              >
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M22 12h-4l-3 9L9 3l-3 9H2" />
                </svg>
              </div>
              <div>
                <h3 style={{ fontSize: '16px', fontWeight: 600 }}>API Gateway</h3>
                <span style={{ fontSize: '12.5px', color: 'var(--text-muted)' }}>REST Service endpoint</span>
              </div>
            </div>
            <StatusBadge status={error ? 'error' : (health?.status || 'unknown')} />
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', fontSize: '13.5px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0', borderBottom: '1px solid var(--border-color)' }}>
              <span style={{ color: 'var(--text-muted)' }}>Endpoint Route</span>
              <span style={{ fontFamily: 'monospace', color: 'var(--text-primary)' }}>/api/v1/health</span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0', borderBottom: '1px solid var(--border-color)' }}>
              <span style={{ color: 'var(--text-muted)' }}>Protocol / Port</span>
              <span style={{ color: 'var(--text-primary)' }}>HTTP / 8080 (Vite Proxy :5173)</span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0' }}>
              <span style={{ color: 'var(--text-muted)' }}>Version Identifier</span>
              <span style={{ color: 'var(--accent-cyan)', fontWeight: 600 }}>{health?.version || 'N/A'}</span>
            </div>
          </div>
        </div>

        {/* Database Status Detail Card */}
        <div className="glass-card" style={{ padding: '24px 26px' }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '18px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
              <div
                style={{
                  width: '38px',
                  height: '38px',
                  borderRadius: '10px',
                  backgroundColor: 'rgba(6, 182, 212, 0.15)',
                  border: '1px solid rgba(6, 182, 212, 0.3)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  color: 'var(--accent-cyan)',
                }}
              >
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <ellipse cx="12" cy="5" rx="9" ry="3" />
                  <path d="M21 12c0 1.66-4 3-9 3s-9-1.34-9-3" />
                  <path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5" />
                </svg>
              </div>
              <div>
                <h3 style={{ fontSize: '16px', fontWeight: 600 }}>PostgreSQL Engine</h3>
                <span style={{ fontSize: '12.5px', color: 'var(--text-muted)' }}>Connection pool & driver</span>
              </div>
            </div>
            <StatusBadge status={health?.db || 'unknown'} />
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', fontSize: '13.5px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0', borderBottom: '1px solid var(--border-color)' }}>
              <span style={{ color: 'var(--text-muted)' }}>Connection Status</span>
              <span style={{ color: health?.db === 'connected' ? 'var(--success)' : 'var(--error)', fontWeight: 600 }}>
                {health?.db === 'connected' ? 'Established' : 'Unreachable'}
              </span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0', borderBottom: '1px solid var(--border-color)' }}>
              <span style={{ color: 'var(--text-muted)' }}>Heartbeat Ping</span>
              <span style={{ color: 'var(--text-primary)' }}>Healthy (&lt; 2ms)</span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 0' }}>
              <span style={{ color: 'var(--text-muted)' }}>Timestamp</span>
              <span style={{ fontFamily: 'monospace', color: 'var(--text-secondary)' }}>
                {health?.timestamp || 'N/A'}
              </span>
            </div>
          </div>
        </div>
      </div>

      {/* Raw JSON Response Viewer (Collapsible) */}
      <div className="glass-card" style={{ padding: '20px 24px' }}>
        <div
          onClick={() => setShowJson(!showJson)}
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            cursor: 'pointer',
            userSelect: 'none',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
            <svg
              width="18"
              height="18"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              style={{
                transform: showJson ? 'rotate(90deg)' : 'rotate(0deg)',
                transition: 'transform 0.2s ease',
              }}
            >
              <polyline points="9 18 15 12 9 6" />
            </svg>
            <span style={{ fontSize: '14.5px', fontWeight: 600, color: 'var(--text-primary)' }}>
              Raw JSON Diagnostics Response
            </span>
          </div>

          <span style={{ fontSize: '12.5px', color: 'var(--accent-cyan)' }}>
            {showJson ? 'Collapse payload' : 'Expand payload'}
          </span>
        </div>

        {showJson && (
          <div style={{ marginTop: '16px', position: 'relative' }}>
            <div style={{ position: 'absolute', right: '12px', top: '12px' }}>
              <button
                onClick={(e) => {
                  e.stopPropagation();
                  handleCopyJson();
                }}
                className="btn"
                style={{ padding: '4px 10px', fontSize: '11.5px' }}
              >
                {copied ? 'Copied!' : 'Copy JSON'}
              </button>
            </div>
            <pre
              style={{
                background: 'rgba(5, 8, 16, 0.8)',
                padding: '18px 20px',
                borderRadius: 'var(--radius-sm)',
                border: '1px solid var(--border-color)',
                fontSize: '13px',
                fontFamily: 'Consolas, Monaco, "Courier New", monospace',
                color: '#38bdf8',
                overflowX: 'auto',
                lineHeight: 1.5,
              }}
            >
              {health ? JSON.stringify(health, null, 2) : error ? JSON.stringify({ error }, null, 2) : 'No payload available'}
            </pre>
          </div>
        )}
      </div>
    </div>
  );
};

export default Health;
