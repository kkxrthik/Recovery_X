import React, { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { authApi, saasApi, STORAGE_KEYS } from '../api/client';
import type { Organization, Role, User } from '../types';

interface AuthContextValue {
  user: User | null;
  organizations: Organization[];
  activeOrgId: string;
  activeClusterId: string;
  loading: boolean;
  login: (email: string, password: string) => Promise<void>;
  register: (email: string, name: string, password: string, role?: Role) => Promise<void>;
  logout: () => Promise<void>;
  switchOrg: (orgId: string) => void;
  setActiveClusterId: (clusterId: string) => void;
  refreshSession: () => Promise<void>;
  hasMinRole: (required: Role) => boolean;
}

const ROLE_RANK: Record<Role, number> = {
  VIEWER: 1,
  OPERATOR: 2,
  ADMIN: 3,
};

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [user, setUser] = useState<User | null>(() => {
    try {
      const raw = localStorage.getItem(STORAGE_KEYS.USER);
      return raw ? (JSON.parse(raw) as User) : null;
    } catch {
      return null;
    }
  });
  const [organizations, setOrganizations] = useState<Organization[]>([]);
  const [activeOrgId, setActiveOrgId] = useState<string>(
    () => localStorage.getItem(STORAGE_KEYS.ORG_ID) || ''
  );
  const [activeClusterId, setActiveClusterId] = useState<string>('recoverx-default');
  const [loading, setLoading] = useState<boolean>(
    () => Boolean(localStorage.getItem(STORAGE_KEYS.ACCESS_TOKEN))
  );

  const loadOrganizations = useCallback(async (fallbackOrgId?: string) => {
    try {
      const orgs = await saasApi.listOrganizations();
      setOrganizations(orgs);
      const current = localStorage.getItem(STORAGE_KEYS.ORG_ID);
      if (current && orgs.some((o) => o.id === current)) {
        setActiveOrgId(current);
      } else if (orgs.length > 0) {
        localStorage.setItem(STORAGE_KEYS.ORG_ID, orgs[0].id);
        setActiveOrgId(orgs[0].id);
      } else if (fallbackOrgId) {
        localStorage.setItem(STORAGE_KEYS.ORG_ID, fallbackOrgId);
        setActiveOrgId(fallbackOrgId);
      }
    } catch {
      // ignore if unauthenticated
    }
  }, []);

  const refreshSession = useCallback(async () => {
    const token = localStorage.getItem(STORAGE_KEYS.ACCESS_TOKEN);
    if (!token) {
      setUser(null);
      setOrganizations([]);
      setLoading(false);
      return;
    }
    try {
      const me = await authApi.me();
      setUser(me);
      localStorage.setItem(STORAGE_KEYS.USER, JSON.stringify(me));
      await loadOrganizations(me.org_id);
    } catch {
      localStorage.removeItem(STORAGE_KEYS.ACCESS_TOKEN);
      localStorage.removeItem(STORAGE_KEYS.REFRESH_TOKEN);
      localStorage.removeItem(STORAGE_KEYS.USER);
      setUser(null);
      setOrganizations([]);
    } finally {
      setLoading(false);
    }
  }, [loadOrganizations]);

  useEffect(() => {
    void refreshSession();
  }, [refreshSession]);

  const persistAuth = useCallback(
    async (res: { user: User; tokens: { access_token: string; refresh_token: string } }) => {
      localStorage.setItem(STORAGE_KEYS.ACCESS_TOKEN, res.tokens.access_token);
      localStorage.setItem(STORAGE_KEYS.REFRESH_TOKEN, res.tokens.refresh_token);
      localStorage.setItem(STORAGE_KEYS.USER, JSON.stringify(res.user));
      if (res.user.org_id) {
        localStorage.setItem(STORAGE_KEYS.ORG_ID, res.user.org_id);
        setActiveOrgId(res.user.org_id);
      }
      setUser(res.user);
      await loadOrganizations(res.user.org_id);
    },
    [loadOrganizations]
  );

  const login = useCallback(
    async (email: string, password: string) => {
      const res = await authApi.login({ email, password });
      await persistAuth(res);
    },
    [persistAuth]
  );

  const register = useCallback(
    async (email: string, name: string, password: string, role?: Role) => {
      const res = await authApi.register({ email, name, password, role });
      await persistAuth(res);
    },
    [persistAuth]
  );

  const logout = useCallback(async () => {
    try {
      await authApi.logout();
    } catch {
      // always clear local session
    } finally {
      localStorage.removeItem(STORAGE_KEYS.ACCESS_TOKEN);
      localStorage.removeItem(STORAGE_KEYS.REFRESH_TOKEN);
      localStorage.removeItem(STORAGE_KEYS.USER);
      localStorage.removeItem(STORAGE_KEYS.ORG_ID);
      setUser(null);
      setOrganizations([]);
      setActiveOrgId('');
    }
  }, []);

  const switchOrg = useCallback((orgId: string) => {
    localStorage.setItem(STORAGE_KEYS.ORG_ID, orgId);
    setActiveOrgId(orgId);
  }, []);

  const hasMinRole = useCallback(
    (required: Role) => {
      if (!user) return false;
      const activeOrg = organizations.find((o) => o.id === activeOrgId);
      const effectiveRole = activeOrg?.role || user.role;
      return (ROLE_RANK[effectiveRole] || 0) >= ROLE_RANK[required];
    },
    [user, organizations, activeOrgId]
  );

  return (
    <AuthContext.Provider
      value={{
        user,
        organizations,
        activeOrgId,
        activeClusterId,
        loading,
        login,
        register,
        logout,
        switchOrg,
        setActiveClusterId,
        refreshSession,
        hasMinRole,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside AuthProvider');
  }
  return ctx;
}
