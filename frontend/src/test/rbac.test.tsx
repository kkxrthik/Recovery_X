import { render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { STORAGE_KEYS } from '../api/client';
import { AuthProvider, useAuth } from '../context/AuthContext';
import type { Role } from '../types';

vi.mock('../api/client', async () => {
  const actual = await vi.importActual<typeof import('../api/client')>('../api/client');
  return {
    ...actual,
    authApi: {
      ...actual.authApi,
      me: vi.fn(),
    },
    saasApi: {
      ...actual.saasApi,
      listOrganizations: vi.fn().mockResolvedValue([]),
    },
  };
});

import { authApi } from '../api/client';

function RbacProbe() {
  const { user, hasMinRole } = useAuth();
  return (
    <div>
      <span data-testid="role">{user?.role || 'none'}</span>
      <span data-testid="can-view">{String(hasMinRole('VIEWER'))}</span>
      <span data-testid="can-operate">{String(hasMinRole('OPERATOR'))}</span>
      <span data-testid="can-admin">{String(hasMinRole('ADMIN'))}</span>
    </div>
  );
}

function seedUser(role: Role) {
  const mockUser = {
    id: 'u-1',
    email: 'test@recoverx.io',
    name: 'Test User',
    role,
    is_active: true,
    created_at: new Date().toISOString(),
  };
  localStorage.setItem(STORAGE_KEYS.ACCESS_TOKEN, 'mock-token');
  localStorage.setItem(STORAGE_KEYS.USER, JSON.stringify(mockUser));
  vi.mocked(authApi.me).mockResolvedValue(mockUser);
}

describe('RBAC hasMinRole', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks();
  });

  it('grants VIEWER only viewer access', async () => {
    seedUser('VIEWER');
    render(
      <AuthProvider>
        <RbacProbe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('role')).toHaveTextContent('VIEWER'));
    expect(screen.getByTestId('can-view')).toHaveTextContent('true');
    expect(screen.getByTestId('can-operate')).toHaveTextContent('false');
    expect(screen.getByTestId('can-admin')).toHaveTextContent('false');
  });

  it('grants OPERATOR viewer and operator access', async () => {
    seedUser('OPERATOR');
    render(
      <AuthProvider>
        <RbacProbe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('role')).toHaveTextContent('OPERATOR'));
    expect(screen.getByTestId('can-view')).toHaveTextContent('true');
    expect(screen.getByTestId('can-operate')).toHaveTextContent('true');
    expect(screen.getByTestId('can-admin')).toHaveTextContent('false');
  });

  it('grants ADMIN all access levels', async () => {
    seedUser('ADMIN');
    render(
      <AuthProvider>
        <RbacProbe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('role')).toHaveTextContent('ADMIN'));
    expect(screen.getByTestId('can-view')).toHaveTextContent('true');
    expect(screen.getByTestId('can-operate')).toHaveTextContent('true');
    expect(screen.getByTestId('can-admin')).toHaveTextContent('true');
  });
});
