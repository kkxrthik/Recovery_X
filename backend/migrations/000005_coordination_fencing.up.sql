-- 000005_coordination_fencing.up.sql
-- RecoverX Prompt 5: Distributed Coordination and Verified Fencing

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Coordination and Leadership Events
CREATE TABLE IF NOT EXISTS coordination_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id VARCHAR(100) NOT NULL DEFAULT 'default',
    event_type VARCHAR(100) NOT NULL, -- leader_elected, leader_resigned, leadership_lost, quorum_lost, quorum_restored, lease_renewed
    leader_id VARCHAR(255) NOT NULL,
    lease_id BIGINT NOT NULL DEFAULT 0,
    term BIGINT NOT NULL DEFAULT 0,
    quorum_healthy BOOLEAN NOT NULL DEFAULT true,
    active_members INT NOT NULL DEFAULT 0,
    total_members INT NOT NULL DEFAULT 3,
    message TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_coordination_events_cluster ON coordination_events (cluster_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_coordination_events_type ON coordination_events (event_type, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_coordination_events_occurred ON coordination_events (occurred_at DESC);

-- 2. Fencing Actions and Verification History
CREATE TABLE IF NOT EXISTS fencing_actions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id VARCHAR(100) NOT NULL DEFAULT 'default',
    node_id VARCHAR(100) NOT NULL,
    action VARCHAR(50) NOT NULL, -- fence, unfence
    method VARCHAR(50) NOT NULL, -- read_only_demote, process_kill, network_isolate, multi_barrier
    status VARCHAR(50) NOT NULL DEFAULT 'initiated', -- initiated, verified, failed, unverified
    verified BOOLEAN NOT NULL DEFAULT false,
    verification_details TEXT NOT NULL DEFAULT '',
    executed_by VARCHAR(100) NOT NULL DEFAULT 'controller',
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_fencing_actions_node ON fencing_actions (node_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_fencing_actions_status ON fencing_actions (status);

-- 3. Fencing Probe Table (used to verify a node cannot accept writes)
CREATE TABLE IF NOT EXISTS fencing_probe (
    id INT PRIMARY KEY,
    probe_payload TEXT NOT NULL,
    probed_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
