import React from 'react';

export interface BarDatum {
  label: string;
  measured: number;
  target?: number;
  unit?: string;
}

export const BarComparisonChart: React.FC<{
  data: BarDatum[];
  height?: number;
}> = ({ data, height = 180 }) => {
  if (data.length === 0) return null;
  const maxVal = Math.max(
    1,
    ...data.flatMap((d) => [d.measured, d.target ?? 0])
  );

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <svg
        viewBox={`0 0 600 ${height}`}
        style={{ width: '100%', height, overflow: 'visible' }}
        role="img"
        aria-label="Measured vs target comparison chart"
      >
        {data.map((d, idx) => {
          const groupW = 600 / data.length;
          const x = idx * groupW + groupW * 0.2;
          const barW = Math.min(34, groupW * 0.28);
          const chartH = height - 34;
          const mH = (d.measured / maxVal) * chartH;
          const tH = d.target !== undefined ? (d.target / maxVal) * chartH : 0;

          return (
            <g key={d.label}>
              <rect
                x={x}
                y={chartH - mH}
                width={barW}
                height={Math.max(2, mH)}
                rx={3}
                fill="var(--accent-primary)"
              />
              {d.target !== undefined && (
                <rect
                  x={x + barW + 6}
                  y={chartH - tH}
                  width={barW}
                  height={Math.max(2, tH)}
                  rx={3}
                  fill="rgba(148, 163, 184, 0.35)"
                />
              )}
              <text
                x={x + (d.target !== undefined ? barW : barW / 2)}
                y={height - 10}
                textAnchor="middle"
                fill="var(--text-secondary)"
                fontSize={11}
              >
                {d.label}
              </text>
              <text
                x={x + barW / 2}
                y={Math.max(12, chartH - mH - 4)}
                textAnchor="middle"
                fill="var(--text-primary)"
                fontSize={10}
              >
                {d.measured}{d.unit || ''}
              </text>
            </g>
          );
        })}
      </svg>
      <div style={{ display: 'flex', gap: 16, fontSize: 12, color: 'var(--text-secondary)' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <span style={{ width: 10, height: 10, borderRadius: 2, background: 'var(--accent-primary)' }} />
          Measured
        </span>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <span style={{ width: 10, height: 10, borderRadius: 2, background: 'rgba(148,163,184,0.35)' }} />
          Configured Target / SLO
        </span>
      </div>
    </div>
  );
};
