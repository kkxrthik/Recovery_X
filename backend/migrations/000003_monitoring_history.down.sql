-- 000003_monitoring_history.down.sql
DROP TABLE IF EXISTS cluster_state_changes;
DROP TABLE IF EXISTS monitoring_failures;
DROP TABLE IF EXISTS wal_positions_history;
DROP TABLE IF EXISTS replication_history;
DROP TABLE IF EXISTS node_health_history;
