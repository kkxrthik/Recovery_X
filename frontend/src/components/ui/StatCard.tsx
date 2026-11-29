import React from 'react';

interface StatCardProps {
  label: string;
  value: string | number;
  sub?: string;
  tone?: 'default' | 'success' | 'warning' | 'error' | 'info';
  icon?: React.ReactNode;
}

const TONE_COLOR: Record<NonNullable<StatCardProps['tone']>, string> = {
  default: 'var(--text-primary)',
  success: 'var(--success)',
  warning: 'var(--warning)',
  error: 'var(--error)',
  info: 'var(--info)',
};

export const StatCard: React.FC<StatCardProps> = ({
  label,
  value,
  sub,
  tone = 'default',
  icon,
}) => (
  <div className="stat-card">
    <div className="stat-label">
      <span>{label}</span>
      {icon}
    </div>
    <div className="stat-value" style={{ color: TONE_COLOR[tone] }}>
      {value}
    </div>
    {sub && <div className="stat-sub">{sub}</div>}
  </div>
);
