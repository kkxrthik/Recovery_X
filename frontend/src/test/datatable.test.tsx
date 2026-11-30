import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { DataTable } from '../components/ui/DataTable';
import type { Column } from '../components/ui/DataTable';

interface RowItem {
  id: string;
  name: string;
  role: string;
}

const ROWS: RowItem[] = Array.from({ length: 12 }, (_, idx) => ({
  id: `id-${idx + 1}`,
  name: `node-${idx + 1}`,
  role: idx === 0 ? 'primary' : 'replica',
}));

const COLUMNS: Column<RowItem>[] = [
  { key: 'name', header: 'Name', render: (r) => r.name },
  { key: 'role', header: 'Role', render: (r) => r.role },
];

describe('DataTable', () => {
  it('paginates rows and navigates pages', () => {
    render(
      <DataTable<RowItem>
        rows={ROWS}
        columns={COLUMNS}
        rowKey={(r) => r.id}
        pageSize={5}
      />,
    );

    expect(screen.getByText('node-1')).toBeInTheDocument();
    expect(screen.queryByText('node-6')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(screen.getByText('node-6')).toBeInTheDocument();
    expect(screen.queryByText('node-1')).not.toBeInTheDocument();
  });

  it('filters rows with searchFilter', () => {
    render(
      <DataTable<RowItem>
        rows={ROWS}
        columns={COLUMNS}
        rowKey={(r) => r.id}
        searchPlaceholder="Search nodes..."
        searchFilter={(r, q) => r.name.toLowerCase().includes(q) || r.role.toLowerCase().includes(q)}
      />,
    );

    const input = screen.getByPlaceholderText('Search nodes...');
    fireEvent.change(input, { target: { value: 'primary' } });
    expect(screen.getByText('node-1')).toBeInTheDocument();
    expect(screen.queryByText('node-2')).not.toBeInTheDocument();
  });
});
