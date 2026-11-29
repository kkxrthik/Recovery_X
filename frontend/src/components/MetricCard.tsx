import React from 'react';

export interface MetricCardProps {
  title: string;
  value: string | number;
  subtitle?: string;
  trend?: 'up' | 'down' | 'stable';
  icon?: React.ReactNode;
  accentColor?: string;
}

export const MetricCard: React.FC<MetricCardProps> = ({
  title,
  value,
  subtitle,
  trend,
  icon,
  accentColor = '#7c3aed',
}) => {
  return (
    <div
      className="glass-card metric-card"
      style={{
        padding: '22px 24px',
        position: 'relative',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        minHeight: '138px',
        borderLeft: `4px solid ${accentColor}`,
        transition: 'transform 0.25s ease, border-color 0.25s ease, box-shadow 0.25s ease',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '14px' }}>
        <span
          style={{
            fontSize: '13px',
            fontWeight: 500,
            color: 'var(--text-secondary)',
            textTransform: 'uppercase',
            letterSpacing: '0.05em',
          }}
        >
          {title}
        </span>
        {icon && (
          <div
            style={{
              width: '38px',
              height: '38px',
              borderRadius: '10px',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              background: `linear-gradient(135deg, ${accentColor}25, ${accentColor}10)`,
              border: `1px solid ${accentColor}40`,
              color: accentColor,
              flexShrink: 0,
            }}
          >
            {icon}
          </div>
        )}
      </div>

      <div>
        <div style={{ display: 'flex', alignItems: 'baseline', gap: '10px' }}>
          <span
            style={{
              fontSize: '26px',
              fontWeight: 700,
              color: 'var(--text-primary)',
              lineHeight: 1.2,
              letterSpacing: '-0.02em',
            }}
          >
            {value}
          </span>
          {trend && (
            <span
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                fontSize: '12px',
                fontWeight: 600,
                color:
                  trend === 'up'
                    ? 'var(--success)'
                    : trend === 'down'
                    ? 'var(--error)'
                    : 'var(--text-muted)',
              }}
            >
              {trend === 'up' && '▲'}
              {trend === 'down' && '▼'}
              {trend === 'stable' && '—'}
            </span>
          )}
        </div>

        {subtitle && (
          <p
            style={{
              marginTop: '6px',
              fontSize: '12.5px',
              color: 'var(--text-muted)',
              fontWeight: 400,
            }}
          >
            {subtitle}
          </p>
        )}
      </div>

      <style>{`
        .metric-card:hover {
          transform: translateY(-2px);
          box-shadow: 0 10px 30px rgba(0, 0, 0, 0.45), 0 0 15px ${accentColor}20;
          border-color: rgba(255, 255, 255, 0.16);
        }
      `}</style>
    </div>
  );
};

export default MetricCard;
