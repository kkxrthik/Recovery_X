import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { StatusBadge } from '../components/ui/StatusBadge';

describe('StatusBadge', () => {
  it('renders healthy with badge-success class', () => {
    render(<StatusBadge status="healthy" />);
    const el = screen.getByText('healthy');
    expect(el).toHaveClass('badge', 'badge-success');
  });

  it('renders fenced and failed with badge-error class', () => {
    render(
      <>
        <StatusBadge status="fenced" />
        <StatusBadge status="failed" label="Failure" />
      </>,
    );
    expect(screen.getByText('fenced')).toHaveClass('badge-error');
    expect(screen.getByText('Failure')).toHaveClass('badge-error');
  });

  it('renders warning and degraded with badge-warning class', () => {
    render(<StatusBadge status="degraded" />);
    expect(screen.getByText('degraded')).toHaveClass('badge-warning');
  });

  it('renders admin with badge-accent and unknown with badge-neutral', () => {
    render(
      <>
        <StatusBadge status="ADMIN" />
        <StatusBadge status={undefined} />
      </>,
    );
    expect(screen.getByText('ADMIN')).toHaveClass('badge-accent');
    expect(screen.getByText('unknown')).toHaveClass('badge-neutral');
  });
});
