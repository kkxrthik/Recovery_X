import React from 'react';
import { AlertTriangle, Inbox } from 'lucide-react';

export const ErrorBanner: React.FC<{
  message: string;
  onRetry?: () => void;
}> = ({ message, onRetry }) => (
  <div className="banner banner-error" role="alert">
    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
      <AlertTriangle size={16} />
      <span>{message}</span>
    </div>
    {onRetry && (
      <button type="button" className="btn btn-secondary btn-sm" onClick={onRetry}>
        Retry
      </button>
    )}
  </div>
);

export const EmptyState: React.FC<{
  title: string;
  description?: string;
  action?: React.ReactNode;
}> = ({ title, description, action }) => (
  <div className="empty-state">
    <Inbox size={28} color="var(--text-muted)" />
    <div style={{ fontWeight: 600, color: 'var(--text-primary)' }}>{title}</div>
    {description && <div style={{ fontSize: 13, maxWidth: 420 }}>{description}</div>}
    {action}
  </div>
);

export const LoadingSkeleton: React.FC<{ rows?: number }> = ({ rows = 4 }) => (
  <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
    {Array.from({ length: rows }).map((_, i) => (
      <div
        key={i}
        className="skeleton"
        style={{ width: i === 0 ? '45%' : i % 2 === 0 ? '90%' : '75%', height: 18 }}
      />
    ))}
  </div>
);
