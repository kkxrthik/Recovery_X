import React from 'react';

interface StatusBadgeProps {
  status?: string | null;
  label?: string;
}

const TONE_MAP: Record<string, string> = {
  healthy: 'badge-success',
  ok: 'badge-success',
  active: 'badge-success',
  completed: 'badge-success',
  passed: 'badge-success',
  verified: 'badge-success',
  streaming: 'badge-success',
  primary: 'badge-accent',
  admin: 'badge-accent',
  replica: 'badge-info',
  operator: 'badge-info',
  running: 'badge-info',
  in_progress: 'badge-info',
  restore_in_progress: 'badge-info',
  wal_replay_in_progress: 'badge-info',
  validating: 'badge-info',
  suspected: 'badge-warning',
  degraded: 'badge-warning',
  pending: 'badge-warning',
  warning: 'badge-warning',
  maintenance: 'badge-warning',
  manual_intervention_required: 'badge-warning',
  fenced: 'badge-error',
  unavailable: 'badge-error',
  failed: 'badge-error',
  error: 'badge-error',
  critical: 'badge-error',
  revoked: 'badge-error',
  viewer: 'badge-neutral',
};

export const StatusBadge: React.FC<StatusBadgeProps> = ({ status, label }) => {
  const key = (status || 'unknown').toLowerCase().trim();
  const cls = TONE_MAP[key] || 'badge-neutral';
  return <span className={`badge ${cls}`}>{label || status || 'unknown'}</span>;
};
