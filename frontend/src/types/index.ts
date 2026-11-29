export type Role = 'ADMIN' | 'OPERATOR' | 'VIEWER';

export interface User {
  id: string;
  email: string;
  name: string;
  role: Role;
  is_active: boolean;
  org_id?: string;
  created_at: string;
}

export interface TokenPair {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  session_id?: string;
}

export interface AuthResult {
  user: User;
  tokens: TokenPair;
}

export interface SessionInfo {
  id: string;
  user_id: string;
  user_agent: string;
  ip_address: string;
  expires_at: string;
  revoked_at?: string | null;
  created_at: string;
}

export interface Organization {
  id: string;
  name: string;
  slug: string;
  created_by?: string;
  role?: Role;
  created_at: string;
}

export interface OrgMember {
  id: string;
  organization_id: string;
  user_id: string;
  email: string;
  name: string;
  role: Role;
  created_at: string;
}

export interface Invitation {
  id: string;
  organization_id: string;
  email: string;
  role: Role;
  token: string;
  accepted_at?: string | null;
  expires_at: string;
  created_at: string;
}

export interface Project {
  id: string;
  organization_id: string;
  name: string;
  slug: string;
  description: string;
  created_at: string;
}

export interface ManagedCluster {
  id: string;
  organization_id: string;
  project_id: string;
  cluster_key: string;
  name: string;
  stanza: string;
  environment: string;
  status: string;
  monitoring_config: Record<string, unknown>;
  failure_detection_config: Record<string, unknown>;
  backup_config: Record<string, unknown>;
  wal_archiving_config: Record<string, unknown>;
  replication_config: Record<string, unknown>;
  recovery_policy: Record<string, unknown>;
  failover_policy: Record<string, unknown>;
  notification_config: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface ManagedNode {
  id: string;
  cluster_id: string;
  organization_id: string;
  node_key: string;
  name: string;
  role: 'primary' | 'replica';
  host: string;
  port: number;
  status: string;
  db_user: string;
  has_credentials: boolean;
  node_config: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface HealthResponse {
  status: string;
  service?: string;
  version?: string;
  database?: string;
  db?: string;
  timestamp?: string;
  uptime?: string;
}

export interface ClusterNode {
  id?: string;
  name: string;
  role: string;
  host: string;
  port: number;
  status: string;
  state?: string;
  lag_bytes?: number;
  lag_ms?: number;
  wal_lsn?: string;
  timeline?: number;
  is_primary?: boolean;
  last_seen?: string;
  uptime?: string;
  pg_version?: string;
}

export interface MonitoringClusterSummary {
  cluster_id: string;
  name?: string;
  status: string;
  primary_node?: string;
  node_count?: number;
  healthy_nodes?: number;
  degraded_nodes?: number;
  unavailable_nodes?: number;
  replication_lag_ms?: number;
  last_backup_at?: string;
  updated_at?: string;
}

export interface ClusterHealthDetail {
  cluster_id: string;
  status: string;
  primary?: ClusterNode;
  nodes?: ClusterNode[];
  healthy_count?: number;
  suspected_count?: number;
  unavailable_count?: number;
  max_replication_lag_bytes?: number;
  max_replication_lag_ms?: number;
  wal_replay_status?: string;
  backup_health?: string;
}

export interface ReplicationOverview {
  primary_host?: string;
  primary_lsn?: string;
  timeline?: number;
  replicas?: Array<{
    name?: string;
    application_name?: string;
    client_addr?: string;
    state?: string;
    sync_state?: string;
    sent_lsn?: string;
    write_lsn?: string;
    flush_lsn?: string;
    replay_lsn?: string;
    lag_bytes?: number;
    lag_ms?: number;
    replay_lag?: string;
  }>;
  slots?: Array<{
    slot_name: string;
    plugin?: string;
    slot_type: string;
    active: boolean;
    restart_lsn?: string;
    confirmed_flush_lsn?: string;
    retained_bytes?: number;
  }>;
  desync_detected?: boolean;
}

export interface WALStatus {
  node_id?: string;
  current_lsn?: string;
  receive_lsn?: string;
  replay_lsn?: string;
  timeline?: number;
  archive_ready_count?: number;
  archive_failed_count?: number;
  last_archived_wal?: string;
  last_archived_time?: string;
  last_failed_wal?: string;
  wal_replay_paused?: boolean;
}

export interface FailureEvent {
  id: string;
  cluster_id?: string;
  node_id?: string;
  node_name?: string;
  event_type?: string;
  severity?: string;
  from_state?: string;
  to_state?: string;
  reason?: string;
  details?: string;
  created_at: string;
}

export interface FailoverEligibility {
  cluster_id: string;
  eligible: boolean;
  reason?: string;
  primary_state?: string;
  candidates?: Array<{
    node_id: string;
    host?: string;
    lag_bytes?: number;
    lag_ms?: number;
    eligible?: boolean;
    reason?: string;
  }>;
}

export interface CoordinationStatus {
  cluster_id?: string;
  leader_id?: string;
  is_leader?: boolean;
  lease_ttl_sec?: number;
  epoch?: number;
  endpoints?: string[];
  healthy?: boolean;
  last_heartbeat?: string;
}

export interface FencingStatus {
  cluster_id?: string;
  nodes?: Array<{
    node_id: string;
    fenced: boolean;
    reason?: string;
    fenced_at?: string;
    fenced_by?: string;
  }>;
}

export interface FailoverEvent {
  id: string;
  cluster_id: string;
  trigger_type?: string;
  reason?: string;
  old_primary_id?: string;
  new_primary_id?: string;
  selected_replica_id?: string;
  state: string;
  promotion_status?: string;
  data_loss_bytes?: number;
  data_loss_risk?: string;
  duration_ms?: number;
  started_at: string;
  completed_at?: string | null;
  error_message?: string;
  timeline?: Array<{
    stage: string;
    status: string;
    message?: string;
    timestamp: string;
  }>;
}

export interface BackupRecord {
  id: string;
  label?: string;
  type: string;
  status: string;
  verified?: boolean;
  verification_status?: string;
  stanza?: string;
  wal_start?: string;
  wal_stop?: string;
  lsn_start?: string;
  lsn_stop?: string;
  size_bytes?: number;
  repo_size_bytes?: number;
  started_at: string;
  completed_at?: string | null;
  error?: string;
}

export interface RecoveryPointsResponse {
  cluster_id: string;
  earliest_recoverable?: string;
  latest_recoverable?: string;
  wal_archive_range?: {
    start_wal?: string;
    end_wal?: string;
    earliest_time?: string;
    latest_time?: string;
    valid?: boolean;
  };
  backups?: BackupRecord[];
}

export interface RecoveryOperation {
  id: string;
  cluster_id: string;
  operation_type: string;
  target_node_id?: string;
  state: string;
  current_stage?: string;
  completed_stages?: string[];
  failed_stages?: string[];
  retry_count?: number;
  max_retries?: number;
  requested_by?: string;
  target_timestamp?: string;
  isolated_target?: boolean;
  verified_recovery_point?: string;
  rto_ms?: number;
  rpo_ms?: number;
  backup_age_sec?: number;
  error_message?: string;
  started_at: string;
  completed_at?: string | null;
  timeline?: Array<{
    stage: string;
    state?: string;
    message: string;
    timestamp: string;
  }>;
  consistency_report?: ConsistencyReport;
}

export interface ConsistencyCheckItem {
  name: string;
  category: 'physical' | 'logical' | string;
  passed: boolean;
  message: string;
  details?: Record<string, unknown>;
}

export interface ConsistencyReport {
  cluster_id: string;
  overall_healthy: boolean;
  physical_consistent?: boolean;
  logical_consistent?: boolean;
  checked_at: string;
  checks: ConsistencyCheckItem[];
}

export interface RTORPOAnalytics {
  analytics: {
    cluster_id: string;
    total_failovers: number;
    completed_failovers: number;
    avg_failover_rto_ms: number;
    max_failover_rto_ms: number;
    total_recoveries: number;
    completed_recoveries: number;
    avg_recovery_rto_ms: number;
    max_recovery_rto_ms: number;
    latest_backup_age_sec: number;
    zero_data_loss_count: number;
    potential_loss_count: number;
    slo_target_rto_ms: number;
    slo_compliant: boolean;
    calculated_at: string;
  };
  slo?: {
    availability: number;
    max_rto: number;
    max_rpo: number;
  };
}

export interface ChaosResult {
  id: string;
  cluster_id: string;
  scenario: string;
  status: string;
  summary: string;
  details?: Record<string, unknown>;
  started_at: string;
  completed_at?: string | null;
}

export interface NotificationItem {
  id: string;
  type: string;
  severity: string;
  title: string;
  message: string;
  cluster_id?: string;
  created_at: string;
}

export interface AuditRecord {
  id: string;
  organization_id?: string;
  user_id?: string;
  actor: string;
  role?: string;
  action: string;
  target: string;
  status: string;
  details: string;
  ip_address?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
}
