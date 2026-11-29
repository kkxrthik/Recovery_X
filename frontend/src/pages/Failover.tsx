import React from 'react';

export const Failover: React.FC = () => {
  return (
    <div className="animate-slide-up flex flex-col gap-6" style={{ width: '100%' }}>
      {/* Header */}
      <div>
        <h1 style={{ fontSize: '28px', fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text-primary)' }}>
          Failover Management
        </h1>
        <p style={{ color: 'var(--text-secondary)', fontSize: '14px', marginTop: '4px' }}>
          Automated disaster recovery drills, split-brain prevention, and zero-data-loss replica promotion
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
            background: 'linear-gradient(135deg, #f59e0b 0%, #ef4444 100%)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            color: '#ffffff',
            boxShadow: '0 0 20px rgba(245, 158, 11, 0.35)',
            marginBottom: '24px',
          }}
        >
          <svg width="38" height="38" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2" />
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
            backgroundColor: 'rgba(245, 158, 11, 0.12)',
            border: '1px solid rgba(245, 158, 11, 0.3)',
            color: 'var(--warning)',
            fontSize: '12px',
            fontWeight: 600,
            letterSpacing: '0.04em',
            marginBottom: '16px',
          }}
        >
          <span>COMING IN NEXT RELEASE</span>
        </div>

        <h2 style={{ fontSize: '24px', fontWeight: 700, color: 'var(--text-primary)', marginBottom: '12px' }}>
          Intelligent Failover Orchestration Engine
        </h2>

        <p style={{ color: 'var(--text-secondary)', maxWidth: '580px', fontSize: '14.5px', lineHeight: 1.6, marginBottom: '32px' }}>
          Execute safe, zero-downtime database promotions with consensus quorum checks, 
          fencing tokens to eliminate split-brain risk, and comprehensive post-mortem audit trails.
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
            <div style={{ color: 'var(--warning)', fontWeight: 600, fontSize: '14px', marginBottom: '4px' }}>
              • Split-Brain Fencing
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Strict STONITH isolation and epoch token validation prevent concurrent primaries.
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
            <div style={{ color: 'var(--accent-cyan)', fontWeight: 600, fontSize: '14px', marginBottom: '4px' }}>
              • Controlled Switchover
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Planned graceful handoff for zero-downtime maintenance and patching.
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
              • Audit Event Timeline
            </div>
            <div style={{ color: 'var(--text-muted)', fontSize: '12.5px' }}>
              Immutable timeline log of triggers, consensus votes, and promotion timings.
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};

export default Failover;
