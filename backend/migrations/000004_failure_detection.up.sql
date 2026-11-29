-- 000004_failure_detection.up.sql
-- RecoverX Prompt 4: Failure Detection, State Machine & Event Tracking

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Failure and State Transition Events
CREATE TABLE IF NOT EXISTS failure_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id VARCHAR(100) NOT NULL DEFAULT 'default',
    node_id VARCHAR(100) NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    severity VARCHAR(50) NOT NULL DEFAULT 'INFO',
    classification VARCHAR(100) NOT NULL DEFAULT '',
    from_state VARCHAR(50) NOT NULL DEFAULT '',
    to_state VARCHAR(50) NOT NULL DEFAULT '',
    consecutive_failures INT NOT NULL DEFAULT 0,
    message TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_failure_events_cluster ON failure_events (cluster_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_failure_events_node ON failure_events (node_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_failure_events_type ON failure_events (event_type, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_failure_events_occurred ON failure_events (occurred_at DESC);

-- 2. Current Node States & Tracking
CREATE TABLE IF NOT EXISTS node_states (
    node_id VARCHAR(100) PRIMARY KEY,
    cluster_id VARCHAR(100) NOT NULL DEFAULT 'default',
    current_state VARCHAR(50) NOT NULL DEFAULT 'HEALTHY',
    previous_state VARCHAR(50) NOT NULL DEFAULT 'HEALTHY',
    consecutive_failures INT NOT NULL DEFAULT 0,
    consecutive_successes INT NOT NULL DEFAULT 0,
    latency_ms DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    last_failure_reason TEXT NOT NULL DEFAULT '',
    last_failure_classification VARCHAR(100) NOT NULL DEFAULT '',
    in_maintenance BOOLEAN NOT NULL DEFAULT false,
    maintenance_reason TEXT NOT NULL DEFAULT '',
    last_state_change TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_health_check TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_node_states_cluster ON node_states (cluster_id);
CREATE INDEX IF NOT EXISTS idx_node_states_state ON node_states (current_state);
