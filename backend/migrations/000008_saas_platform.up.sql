-- Prompt 8: Complete SaaS Backend (Auth, RBAC, Organizations, Projects, Managed Clusters/Nodes, Configs, Audit, Chaos)

-- 1. Users
CREATE TABLE IF NOT EXISTS recoverx.users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    password_hash TEXT NOT NULL,
    global_role VARCHAR(32) NOT NULL DEFAULT 'VIEWER' CHECK (global_role IN ('ADMIN', 'OPERATOR', 'VIEWER')),
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_users_email ON recoverx.users (email);

-- 2. Sessions (refresh token tracking & revocation)
CREATE TABLE IF NOT EXISTS recoverx.sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES recoverx.users(id) ON DELETE CASCADE,
    refresh_token_hash TEXT NOT NULL UNIQUE,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address VARCHAR(64) NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON recoverx.sessions (user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON recoverx.sessions (expires_at);

-- 3. Organizations
CREATE TABLE IF NOT EXISTS recoverx.organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    slug VARCHAR(128) NOT NULL UNIQUE,
    created_by UUID REFERENCES recoverx.users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 4. Organization Memberships
CREATE TABLE IF NOT EXISTS recoverx.organization_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES recoverx.organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES recoverx.users(id) ON DELETE CASCADE,
    role VARCHAR(32) NOT NULL CHECK (role IN ('ADMIN', 'OPERATOR', 'VIEWER')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (organization_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_org_members_user ON recoverx.organization_members (user_id);

-- 5. Organization Invitations
CREATE TABLE IF NOT EXISTS recoverx.organization_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES recoverx.organizations(id) ON DELETE CASCADE,
    email VARCHAR(255) NOT NULL,
    role VARCHAR(32) NOT NULL CHECK (role IN ('ADMIN', 'OPERATOR', 'VIEWER')),
    token VARCHAR(128) NOT NULL UNIQUE,
    invited_by UUID REFERENCES recoverx.users(id) ON DELETE SET NULL,
    accepted_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_org_invites_org ON recoverx.organization_invitations (organization_id);

-- 6. Projects
CREATE TABLE IF NOT EXISTS recoverx.projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES recoverx.organizations(id) ON DELETE CASCADE,
    name VARCHAR(255) NOT NULL,
    slug VARCHAR(128) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (organization_id, slug)
);
CREATE INDEX IF NOT EXISTS idx_projects_org ON recoverx.projects (organization_id);

-- 7. Managed Clusters (SaaS metadata + infrastructure policy configurations)
CREATE TABLE IF NOT EXISTS recoverx.managed_clusters (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES recoverx.organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES recoverx.projects(id) ON DELETE CASCADE,
    cluster_key VARCHAR(128) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    stanza VARCHAR(128) NOT NULL DEFAULT 'recoverx',
    environment VARCHAR(64) NOT NULL DEFAULT 'production',
    status VARCHAR(64) NOT NULL DEFAULT 'healthy',
    monitoring_config JSONB NOT NULL DEFAULT '{"poll_interval_sec":5,"worker_pool_size":5,"collect_wal_metrics":true}'::jsonb,
    failure_detection_config JSONB NOT NULL DEFAULT '{"check_interval_sec":3,"check_timeout_sec":2,"suspect_threshold":1,"unavailable_threshold":3}'::jsonb,
    backup_config JSONB NOT NULL DEFAULT '{"schedule_cron":"0 2 * * *","retention_full":7,"retention_diff":14,"retention_archive":7,"compression":"lz4"}'::jsonb,
    wal_archiving_config JSONB NOT NULL DEFAULT '{"enabled":true,"archive_mode":"on","archive_timeout_sec":60,"repo_path":"/var/lib/pgbackrest"}'::jsonb,
    replication_config JSONB NOT NULL DEFAULT '{"mode":"synchronous","synchronous_commit":"on","max_lag_bytes":10485760}'::jsonb,
    recovery_policy JSONB NOT NULL DEFAULT '{"auto_rejoin_old_primary":false,"require_consistency_check":true,"isolated_pitr_port":5499}'::jsonb,
    failover_policy JSONB NOT NULL DEFAULT '{"auto_failover":true,"require_fencing":true,"require_quorum":true,"max_lag_bytes":10485760}'::jsonb,
    notification_config JSONB NOT NULL DEFAULT '{"enabled":true,"channels":["in_app"],"webhook_url":"","on_failover":true,"on_recovery":true,"on_backup_failure":true}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_managed_clusters_org ON recoverx.managed_clusters (organization_id);
CREATE INDEX IF NOT EXISTS idx_managed_clusters_project ON recoverx.managed_clusters (project_id);

-- 8. Managed Nodes (node registry + AES-256-GCM encrypted credentials)
CREATE TABLE IF NOT EXISTS recoverx.managed_nodes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id UUID NOT NULL REFERENCES recoverx.managed_clusters(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES recoverx.organizations(id) ON DELETE CASCADE,
    node_key VARCHAR(128) NOT NULL,
    name VARCHAR(255) NOT NULL,
    role VARCHAR(32) NOT NULL CHECK (role IN ('primary', 'replica', 'unknown')),
    host VARCHAR(255) NOT NULL,
    port INTEGER NOT NULL DEFAULT 5432 CHECK (port > 0 AND port <= 65535),
    status VARCHAR(64) NOT NULL DEFAULT 'unknown',
    db_user VARCHAR(128) NOT NULL DEFAULT 'recoverx',
    encrypted_credentials TEXT NOT NULL DEFAULT '',
    node_config JSONB NOT NULL DEFAULT '{"max_connections":200,"sslmode":"disable"}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (cluster_id, node_key)
);
CREATE INDEX IF NOT EXISTS idx_managed_nodes_cluster ON recoverx.managed_nodes (cluster_id);
CREATE INDEX IF NOT EXISTS idx_managed_nodes_org ON recoverx.managed_nodes (organization_id);

-- 9. Chaos Testing Results
CREATE TABLE IF NOT EXISTS recoverx.chaos_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id VARCHAR(128) NOT NULL,
    organization_id UUID REFERENCES recoverx.organizations(id) ON DELETE SET NULL,
    scenario VARCHAR(128) NOT NULL,
    status VARCHAR(64) NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_chaos_results_cluster ON recoverx.chaos_results (cluster_id, started_at DESC);

-- 10. Extend audit_log with SaaS multi-tenant & security metadata
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS organization_id UUID;
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS user_id UUID;
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS role VARCHAR(32) NOT NULL DEFAULT '';
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS status VARCHAR(32) NOT NULL DEFAULT 'success';
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS ip_address VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE recoverx.audit_log ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb;
CREATE INDEX IF NOT EXISTS idx_audit_log_org ON recoverx.audit_log (organization_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_action ON recoverx.audit_log (action, created_at DESC);

-- 11. Seed default organization, project, and active cluster/nodes for seamless out-of-the-box operation
INSERT INTO recoverx.organizations (id, name, slug)
VALUES ('00000000-0000-0000-0000-000000000001', 'Default Organization', 'default-org')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO recoverx.projects (id, organization_id, name, slug, description)
VALUES (
    '00000000-0000-0000-0000-000000000010',
    '00000000-0000-0000-0000-000000000001',
    'Default PostgreSQL HA Project',
    'default-project',
    'Primary RecoverX managed PostgreSQL high-availability cluster'
)
ON CONFLICT (organization_id, slug) DO NOTHING;

INSERT INTO recoverx.managed_clusters (id, organization_id, project_id, cluster_key, name, stanza, environment, status)
VALUES (
    '00000000-0000-0000-0000-000000000100',
    '00000000-0000-0000-0000-000000000001',
    '00000000-0000-0000-0000-000000000010',
    'recoverx-default',
    'RecoverX Primary Cluster',
    'recoverx',
    'production',
    'healthy'
)
ON CONFLICT (cluster_key) DO NOTHING;

INSERT INTO recoverx.managed_nodes (cluster_id, organization_id, node_key, name, role, host, port, status, db_user)
VALUES
    ('00000000-0000-0000-0000-000000000100', '00000000-0000-0000-0000-000000000001', 'primary-1', 'postgres-primary', 'primary', 'postgres-primary', 5432, 'healthy', 'recoverx'),
    ('00000000-0000-0000-0000-000000000100', '00000000-0000-0000-0000-000000000001', 'replica1', 'postgres-replica1', 'replica', 'postgres-replica1', 5432, 'healthy', 'recoverx'),
    ('00000000-0000-0000-0000-000000000100', '00000000-0000-0000-0000-000000000001', 'replica2', 'postgres-replica2', 'replica', 'postgres-replica2', 5432, 'healthy', 'recoverx')
ON CONFLICT (cluster_id, node_key) DO NOTHING;
