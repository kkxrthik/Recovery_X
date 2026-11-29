export interface HealthResponse {
  status: 'ok' | 'degraded' | 'error';
  version: string;
  db: 'connected' | 'unreachable';
  timestamp: string;
}

export interface ClusterNode {
  id: string;
  name: string;
  role: 'primary' | 'replica' | 'unknown';
  host: string;
  port: number;
  status: string;
}

export interface FailoverEvent {
  id: string;
  initiated_at: string;
  completed_at: string;
  reason: string;
  from_node: string;
  to_node: string;
  status: string;
}

export interface AppRoute {
  path: string;
  label: string;
  icon: string;
}
