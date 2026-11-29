import React from 'react';

export interface StatusBadgeProps {
  status: string;
  label?: string;
}

export const StatusBadge: React.FC<StatusBadgeProps> = ({ status, label }) => {
  const normalized = (status || '').toLowerCase().trim();

  let color = '#9ca3af'; // default gray
  let bg = 'rgba(156, 163, 175, 0.12)';
  let borderColor = 'rgba(156, 163, 175, 0.25)';
  let animationClass = '';
  let displayText = label || status;

  if (normalized === 'ok' || normalized === 'connected' || normalized === 'healthy' || normalized === 'primary') {
    color = '#10b981';
    bg = 'rgba(16, 185, 129, 0.12)';
    borderColor = 'rgba(16, 185, 129, 0.3)';
    animationClass = 'status-pulse-green';
    if (!label) displayText = normalized === 'connected' ? 'Connected' : 'Operational';
  } else if (normalized === 'degraded' || normalized === 'warning' || normalized === 'replica') {
    color = '#f59e0b';
    bg = 'rgba(245, 158, 11, 0.12)';
    borderColor = 'rgba(245, 158, 11, 0.3)';
    animationClass = 'status-pulse-yellow';
    if (!label) displayText = normalized === 'replica' ? 'Replica' : 'Degraded';
  } else if (
    normalized === 'error' ||
    normalized === 'unreachable' ||
    normalized === 'down' ||
    normalized === 'failed'
  ) {
    color = '#ef4444';
    bg = 'rgba(239, 68, 68, 0.14)';
    borderColor = 'rgba(239, 68, 68, 0.35)';
    animationClass = 'status-pulse-red';
    if (!label) displayText = normalized === 'unreachable' ? 'Unreachable' : 'Critical';
  } else if (!label) {
    displayText = status || 'Unknown';
  }

  return (
    <div
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: '7px',
        padding: '4px 11px',
        borderRadius: '9999px',
        backgroundColor: bg,
        border: `1px solid ${borderColor}`,
        fontSize: '12.5px',
        fontWeight: 500,
        color: color,
        letterSpacing: '0.02em',
        userSelect: 'none',
        transition: 'all 0.2s ease',
      }}
    >
      <span
        className={animationClass}
        style={{
          width: '7px',
          height: '7px',
          borderRadius: '50%',
          backgroundColor: color,
          display: 'inline-block',
          boxShadow: `0 0 6px ${color}`,
        }}
      />
      <span>{displayText}</span>

      <style>{`
        .status-pulse-green {
          animation: pulseGlow 2s infinite ease-in-out;
        }
        .status-pulse-yellow {
          animation: pulseGlowYellow 2.6s infinite ease-in-out;
        }
        .status-pulse-red {
          animation: pulseGlowRed 1.2s infinite ease-in-out;
        }
      `}</style>
    </div>
  );
};

export default StatusBadge;
