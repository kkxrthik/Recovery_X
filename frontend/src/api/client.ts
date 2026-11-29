import axios, { AxiosError, InternalAxiosRequestConfig } from 'axios';
import type {
  AuditRecord,
  AuthResult,
  BackupRecord,
  ChaosResult,
  ClusterHealthDetail,
  ClusterNode,
  ConsistencyReport,
  CoordinationStatus,
  FailoverEligibility,
  FailoverEvent,
  FailureEvent,
  FencingStatus,
  HealthResponse,
  Invitation,
  ManagedCluster,
  ManagedNode,
  MonitoringClusterSummary,
  NotificationItem,
  Organization,
  OrgMember,
  Project,
  RecoveryOperation,
  RecoveryPointsResponse,
  ReplicationOverview,
  RTORPOAnalytics,
  SessionInfo,
  User,
  WALStatus,
} from '../types';

export const STORAGE_KEYS = {
  ACCESS_TOKEN: 'recoverx_access_token',
  REFRESH_TOKEN: 'recoverx_refresh_token',
  USER: 'recoverx_user',
  ORG_ID: 'recoverx_org_id',
} as const;

export const apiClient = axios.create({
  baseURL: '/api',
  timeout: 15000,
  headers: {
    'Content-Type': 'application/json',
  },
});

export function extractApiError(err: unknown, fallback = 'Request failed'): string {
  if (axios.isAxiosError(err)) {
    const data = err.response?.data as { error?: string; message?: string } | undefined;
    if (data?.error) return data.error;
    if (data?.message) return data.message;
    if (err.response?.status === 401) return 'Session expired or unauthorized. Please sign in.';
    if (err.response?.status === 403) return 'Access denied: insufficient permissions or organization isolation.';
    if (err.response?.status === 429) return 'Rate limit exceeded. Please wait before retrying.';
    if (err.message) return err.message;
  }
  if (err instanceof Error) return err.message;
  return fallback;
}

// Attach JWT Bearer token & X-Organization-ID header
apiClient.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  const token = localStorage.getItem(STORAGE_KEYS.ACCESS_TOKEN);
  const orgId = localStorage.getItem(STORAGE_KEYS.ORG_ID);
  if (token) {
    config.headers.Authorization = `Bearer ${token}`;
  }
  if (orgId) {
    config.headers['X-Organization-ID'] = orgId;
  }
  return config;
});

let refreshPromise: Promise<string | null> | null = null;

async function refreshAccessToken(): Promise<string | null> {
  const refreshToken = localStorage.getItem(STORAGE_KEYS.REFRESH_TOKEN);
  if (!refreshToken) return null;
  try {
    const res = await axios.post<AuthResult>('/api/auth/refresh', { refresh_token: refreshToken });
    const next = res.data;
    localStorage.setItem(STORAGE_KEYS.ACCESS_TOKEN, next.tokens.access_token);
    localStorage.setItem(STORAGE_KEYS.REFRESH_TOKEN, next.tokens.refresh_token);
    localStorage.setItem(STORAGE_KEYS.USER, JSON.stringify(next.user));
    return next.tokens.access_token;
  } catch {
    localStorage.removeItem(STORAGE_KEYS.ACCESS_TOKEN);
    localStorage.removeItem(STORAGE_KEYS.REFRESH_TOKEN);
    localStorage.removeItem(STORAGE_KEYS.USER);
    return null;
  }
}

apiClient.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const original = error.config as (InternalAxiosRequestConfig & { _retry?: boolean }) | undefined;
    if (
      error.response?.status === 401 &&
      original &&
      !original._retry &&
      !original.url?.includes('/auth/login') &&
      !original.url?.includes('/auth/register') &&
      !original.url?.includes('/auth/refresh')
    ) {
      original._retry = true;
      if (!refreshPromise) {
        refreshPromise = refreshAccessToken().finally(() => {
          refreshPromise = null;
        });
      }
      const newToken = await refreshPromise;
      if (newToken) {
        original.headers.Authorization = `Bearer ${newToken}`;
        return apiClient(original);
      }
    }
    return Promise.reject(error);
  }
);

// ─── Authentication & Sessions ────────────────────────────────────────────────

export const authApi = {
  register: async (payload: { email: string; name: string; password: string; role?: string }) =>
    (await apiClient.post<AuthResult>('/auth/register', payload)).data,
  login: async (payload: { email: string; password: string }) =>
    (await apiClient.post<AuthResult>('/auth/login', payload)).data,
  logout: async (session_id?: string) =>
    (await apiClient.post('/auth/logout', { session_id })).data,
  me: async () => (await apiClient.get<User>('/auth/me')).data,
  listSessions: async () =>
    (await apiClient.get<{ sessions: SessionInfo[]; count: number }>('/auth/sessions')).data.sessions || [],
  revokeSession: async (sessionId: string) =>
    (await apiClient.delete(`/auth/sessions/${sessionId}`)).data,
};

// ─── Organizations, Projects, Clusters & Nodes ────────────────────────────────

export const saasApi = {
  listOrganizations: async () =>
    (await apiClient.get<{ organizations: Organization[]; count: number }>('/organizations')).data.organizations || [],
  createOrganization: async (payload: { name: string; slug: string }) =>
    (await apiClient.post<Organization>('/organizations', payload)).data,
  listMembers: async (orgId: string) =>
    (await apiClient.get<{ members: OrgMember[]; count: number }>(`/organizations/${orgId}/members`)).data.members || [],
  addOrUpdateMember: async (orgId: string, payload: { email: string; role: string }) =>
    (await apiClient.post<OrgMember>(`/organizations/${orgId}/members`, payload)).data,
  createInvitation: async (orgId: string, payload: { email: string; role: string }) =>
    (await apiClient.post<Invitation>(`/organizations/${orgId}/invitations`, payload)).data,
  acceptInvitation: async (token: string) =>
    (await apiClient.post<OrgMember>('/invitations/accept', { token })).data,
  listProjects: async (orgId: string) =>
    (await apiClient.get<{ projects: Project[]; count: number }>(`/organizations/${orgId}/projects`)).data.projects || [],
  createProject: async (orgId: string, payload: { name: string; slug: string; description: string }) =>
    (await apiClient.post<Project>(`/organizations/${orgId}/projects`, payload)).data,
  listManagedClusters: async (orgId?: string) => {
    const url = orgId ? `/organizations/${orgId}/clusters` : '/saas/clusters';
    return (await apiClient.get<{ clusters: ManagedCluster[]; count: number }>(url)).data.clusters || [];
  },
  registerCluster: async (
    orgId: string,
    payload: { project_id: string; cluster_key: string; name: string; stanza: string; environment: string }
  ) => (await apiClient.post<ManagedCluster>(`/organizations/${orgId}/clusters`, payload)).data,
  getManagedCluster: async (id: string) =>
    (await apiClient.get<ManagedCluster>(`/saas/clusters/${id}`)).data,
  updateClusterConfig: async (id: string, section: string, config: Record<string, unknown>) =>
    (await apiClient.put<ManagedCluster>(`/clusters/${id}/settings/${section}`, config)).data,
  listManagedNodes: async (clusterId: string) =>
    (await apiClient.get<{ nodes: ManagedNode[]; count: number }>(`/clusters/${clusterId}/nodes`)).data.nodes || [],
  registerNode: async (
    clusterId: string,
    payload: {
      node_key: string;
      name: string;
      role: string;
      host: string;
      port: number;
      db_user: string;
      password?: string;
    }
  ) => (await apiClient.post<ManagedNode>(`/clusters/${clusterId}/nodes`, payload)).data,
  updateNodeConfig: async (nodeId: string, config: Record<string, unknown>) =>
    (await apiClient.put<ManagedNode>(`/nodes/${nodeId}/config`, config)).data,
};

// ─── Infrastructure, Monitoring, Replication & WAL ────────────────────────────

export const infraApi = {
  getHealth: async () => (await apiClient.get<HealthResponse>('/health')).data,
  listClusters: async () =>
    (await apiClient.get<{ clusters: MonitoringClusterSummary[]; count: number }>('/clusters')).data.clusters || [],
  getClusterHealth: async (id: string) =>
    (await apiClient.get<ClusterHealthDetail>(`/clusters/${id}/health`)).data,
  listNodes: async () =>
    (await apiClient.get<{ nodes: ClusterNode[]; count: number }>('/nodes')).data.nodes || [],
  getNodeHealth: async (id: string) =>
    (await apiClient.get<ClusterNode>(`/nodes/${id}/health`)).data,
  getNodeState: async (id: string) =>
    (await apiClient.get<Record<string, unknown>>(`/nodes/${id}/state`)).data,
  setNodeMaintenance: async (id: string, enabled: boolean, reason?: string) =>
    (await apiClient.post(`/nodes/${id}/maintenance`, { enabled, reason })).data,
  getNodeReplication: async (id: string) =>
    (await apiClient.get<Record<string, unknown>>(`/nodes/${id}/replication`)).data,
  getNodeWAL: async (id: string) =>
    (await apiClient.get<WALStatus>(`/nodes/${id}/wal`)).data,
  getClusterTopology: async (id: string) =>
    (await apiClient.get<Record<string, unknown>>(`/clusters/${id}/topology`)).data,
  getClusterPrimary: async (id: string) =>
    (await apiClient.get<Record<string, unknown>>(`/clusters/${id}/primary`)).data,
  getReplicationOverview: async () =>
    (await apiClient.get<ReplicationOverview>('/v1/replication/overview')).data,
  getReplicationLag: async () =>
    (await apiClient.get<Record<string, unknown>>('/v1/replication/lag')).data,
  getReplicationSlots: async () =>
    (await apiClient.get<Record<string, unknown>>('/v1/replication/slots')).data,
  getReplicationDesync: async () =>
    (await apiClient.get<Record<string, unknown>>('/v1/replication/desync')).data,
};

// ─── Detection, Coordination, Fencing & Failover ──────────────────────────────

export const failoverApi = {
  listEvents: async () =>
    (await apiClient.get<{ events: FailureEvent[]; count: number }>('/events')).data.events || [],
  getClusterFailures: async (id: string) =>
    (await apiClient.get<{ events: FailureEvent[]; count: number }>(`/clusters/${id}/failures`)).data.events || [],
  getFailoverEligibility: async (id: string) =>
    (await apiClient.get<FailoverEligibility>(`/clusters/${id}/failover-eligibility`)).data,
  getCoordinationStatus: async () =>
    (await apiClient.get<CoordinationStatus>('/coordination/status')).data,
  getCoordinationLeader: async () =>
    (await apiClient.get<Record<string, unknown>>('/coordination/leader')).data,
  listCoordinationEvents: async () =>
    (await apiClient.get<{ events: Record<string, unknown>[]; count: number }>('/coordination/events')).data.events || [],
  getFencingStatus: async () =>
    (await apiClient.get<FencingStatus>('/fencing/status')).data,
  fenceNode: async (nodeId: string, reason: string) =>
    (await apiClient.post('/fencing/fence', { node_id: nodeId, reason })).data,
  unfenceNode: async (nodeId: string, reason: string) =>
    (await apiClient.post('/fencing/unfence', { node_id: nodeId, reason })).data,
  listFailovers: async () =>
    (await apiClient.get<{ events: FailoverEvent[]; count: number }>('/failovers')).data.events || [],
  getFailover: async (id: string) =>
    (await apiClient.get<FailoverEvent>(`/failovers/${id}`)).data,
  triggerFailover: async (clusterId: string, payload: { confirm: boolean; reason: string; target_node_id?: string }) =>
    (await apiClient.post<FailoverEvent>(`/clusters/${clusterId}/failover`, payload)).data,
};

// ─── Backups, PITR, Recovery & Consistency ────────────────────────────────────

export const recoveryApi = {
  listBackups: async () =>
    (await apiClient.get<{ backups: BackupRecord[]; count: number }>('/backups')).data.backups || [],
  getBackupById: async (id: string) =>
    (await apiClient.get<BackupRecord>(`/backups/${id}`)).data,
  triggerBackup: async (type: 'full' | 'diff' | 'incr' = 'full') =>
    (await apiClient.post('/backups/trigger', { type })).data,
  getBackupIntegrity: async () =>
    (await apiClient.get<Record<string, unknown>>('/v1/backup/integrity')).data,
  getArchiveStatus: async () =>
    (await apiClient.get<Record<string, unknown>>('/v1/backup/archive-status')).data,
  getRecoveryPoints: async (clusterId: string) =>
    (await apiClient.get<RecoveryPointsResponse>(`/clusters/${clusterId}/recovery-points`)).data,
  listRecoveries: async (clusterId?: string) => {
    const q = clusterId ? `?cluster_id=${encodeURIComponent(clusterId)}` : '';
    return (await apiClient.get<{ operations: RecoveryOperation[]; count: number }>(`/recovery${q}`)).data.operations || [];
  },
  getRecovery: async (id: string) =>
    (await apiClient.get<RecoveryOperation>(`/recovery/${id}`)).data,
  triggerRecovery: async (
    clusterId: string,
    payload: { operation_type: string; target_node_id?: string; force_base_backup?: boolean; reason?: string }
  ) => (await apiClient.post<RecoveryOperation>(`/clusters/${clusterId}/recovery`, payload)).data,
  triggerPITR: async (
    clusterId: string,
    payload: {
      target_time: string;
      isolated?: boolean;
      target_container?: string;
      approve_production_replace?: boolean;
      reason?: string;
    }
  ) => (await apiClient.post<RecoveryOperation>(`/clusters/${clusterId}/pitr`, payload)).data,
  getConsistency: async (clusterId: string) =>
    (await apiClient.get<ConsistencyReport>(`/clusters/${clusterId}/consistency`)).data,
};

// ─── Reliability, Chaos, Notifications & Audit ────────────────────────────────

export const platformApi = {
  getRTORPOAnalytics: async (clusterId?: string) => {
    const url = clusterId ? `/clusters/${clusterId}/analytics/rto-rpo` : '/analytics/rto-rpo';
    return (await apiClient.get<RTORPOAnalytics>(url)).data;
  },
  listChaosResults: async (clusterId?: string) => {
    const url = clusterId ? `/clusters/${clusterId}/chaos` : '/chaos/results';
    return (await apiClient.get<{ results: ChaosResult[]; count: number }>(url)).data.results || [];
  },
  recordChaosResult: async (
    clusterId: string,
    payload: { scenario: string; status: string; summary: string; details?: Record<string, unknown> }
  ) => (await apiClient.post<ChaosResult>(`/clusters/${clusterId}/chaos`, payload)).data,
  listNotifications: async () =>
    (await apiClient.get<{ notifications: NotificationItem[]; count: number }>('/notifications')).data.notifications || [],
  listAuditLogs: async (params?: { organization_id?: string; actor?: string; action?: string; limit?: number }) => {
    const sp = new URLSearchParams();
    if (params?.organization_id) sp.set('organization_id', params.organization_id);
    if (params?.actor) sp.set('actor', params.actor);
    if (params?.action) sp.set('action', params.action);
    if (params?.limit) sp.set('limit', String(params.limit));
    const q = sp.toString() ? `?${sp.toString()}` : '';
    return (await apiClient.get<{ records: AuditRecord[]; count: number }>(`/audit${q}`)).data.records || [];
  },
  exportAuditCsv: async () => {
    const res = await apiClient.get<Blob>('/audit/export', { responseType: 'blob' });
    return res.data;
  },
};

// Backwards-compatible exports
export const getHealth = infraApi.getHealth;
export const getClusterNodes = infraApi.listNodes;

export default apiClient;
