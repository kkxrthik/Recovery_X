import React from 'react';

export const Cluster: React.FC = () => {
  return (
    <div className="animate-slide-up flex flex-col gap-6" style={{ width: '100%' }}>
      {/* Header */}
      <div>
        <h1 style={{ fontSize: '28px', fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text-primary)' }}>
          Cluster Topology
        </h1>
        <p style={{ color: 'var(--text-secondary)', fontSize: '14px', marginTop: '4px' }}>
          Interactive node mesh, replication lag telemetry, and primary/replica role visualization
        </p>
      </div>

      {/* Feature Showcase Glass Card */}
      <div
        className="glass-card"
        style={{
          padding: '48px 32px',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          textAlign: 'center',
          minHeight: '440px',
        }}
      >
        {/* Gradient Icon */}
        <div
          style={{
            width: '76px',
            height: '76px',
            borderRadius: '20px',
            background: 'var(--accent-gradient)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            color: '#ffffff',
            boxShadow: 'var(--accent-glow)',
            marginBottom: '24px',
          }}
        >
          <svg width="38" height="38" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <rect x="2" y="2" width="20" height="8" rx="2" ry="2" />
            <rect x="2" y="14" width="20" height="8" rx="2" ry="2" />
            <line x1="6" y1="6" x2="6.01" y2="6" />
            <line x1="6" y1="18" x2="6.01" y2="18" />
          </svg>
        </div>

        {/* Release Pill */}
        <div
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: '8px',
            padding: '5px 14px',
            borderRadius: '9999px',
            backgroundColor: 'rgba(6, 182, 212, 0.12)',
            border: '1px solid rgba(6, 182, 212, 0.3)',
            color: 'var(--accent-cyan)',
            fontSize: '12px',
            fontWeight: 600,
            letterSpacing: '0.04em',
            marginBottom: '16px',
          }}
        >
          <span>COMING IN NEXT RELEASE</span>
        </div>

        <h2 style={{ fontSize: '24px', fontWeight: 700, color: 'var(--text-primary)', marginBottom: '12px' }}>
          Real-Time PostgreSQL Cluster Topology
        </h2>

        <p style={{ color: 'var(--text-secondary)', maxWidth: '580px', fontSize: '14.5px', lineHeight: 1.6, marginBottom: '32px' }}>
          The cluster topology visualizer will automatically discover streaming replication standby nodes, 
          track Write-Ahead Log (WAL) byte lag in real time, and monitor inter-node ping latency.
        </p>

        {/* Feature Highlights Grid */}
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))',
            gap: '16px',
            maxWidth: '750px',
            width: '100%',
            textAlign: 'left',
          }}
        >
          <div
            style={{
              padding: '16px',
              borderRadius: 'var(--radius-sm)',
              background: 'rgba(255, 255, 255, 0.02)',
              border: '1px solid var(--border-color)',
            }}
          >
            <div style={{ color: 'var(--accent-cyan)', fontWeight: 600, fontSize: '14px', marginBottom: '4px' }}>
              • Node Role Tracking
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Live primary vs standby standby state monitoring with auto-discovery.
            </div>
          </div>

          <div
            style={{
              padding: '16px',
              borderRadius: 'var(--radius-sm)',
              background: 'rgba(255, 255, 255, 0.02)',
              border: '1px solid var(--border-color)',
            }}
          >
            <div style={{ color: 'var(--accent-purple)', fontWeight: 600, fontSize: '14px', marginBottom: '4px' }}>
              • WAL Lag Telemetry
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Precise byte-level replication delta and flush replay metrics.
            </div>
          </div>

          <div
            style={{
              padding: '16px',
              borderRadius: 'var(--radius-sm)',
              background: 'rgba(255, 255, 255, 0.02)',
              border: '1px solid var(--border-color)',
            }}
          >
            <div style={{ color: 'var(--success)', fontWeight: 600, fontSize: '14px', marginBottom: '4px' }}>
              • Heartbeat Liveness
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Sub-second ping health checks to detect silent node dropouts instantly.
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};

export default Cluster;
