import React from 'react';
import { RefreshCw } from 'lucide-react';

interface PageHeaderProps {
  title: string;
  subtitle?: string;
  lastUpdated?: Date | null;
  refreshing?: boolean;
  onRefresh?: () => void;
  actions?: React.ReactNode;
}

export const PageHeader: React.FC<PageHeaderProps> = ({
  title,
  subtitle,
  lastUpdated,
  refreshing,
  onRefresh,
  actions,
}) => (
  <div className="page-header">
    <div>
      <h1 className="page-title">{title}</h1>
      {subtitle && <p className="page-subtitle">{subtitle}</p>}
    </div>
    <div className="page-actions">
      {lastUpdated && (
        <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
          Updated {lastUpdated.toLocaleTimeString()}
        </span>
      )}
      {onRefresh && (
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={onRefresh}
          disabled={refreshing}
        >
          <RefreshCw size={14} />
          {refreshing ? 'Refreshing...' : 'Refresh'}
        </button>
      )}
      {actions}
    </div>
  </div>
);
