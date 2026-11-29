package coordination

import (
	"time"

	"github.com/google/uuid"
)

// LeaderInfo describes the active controller leader in the cluster.
type LeaderInfo struct {
	LeaderID    string    `json:"leader_id"`
	LeaseID     int64     `json:"lease_id"`
	Term        int64     `json:"term"`
	ElectedAt   time.Time `json:"elected_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	TTLSeconds  int64     `json:"ttl_seconds"`
	IsLeader    bool      `json:"is_leader"`
}

// EtcdMember describes the state and health of a single etcd cluster member.
type EtcdMember struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	PeerURLs   []string `json:"peer_urls"`
	ClientURLs []string `json:"client_urls"`
	IsHealthy  bool     `json:"is_healthy"`
	IsLeader   bool     `json:"is_leader"`
	LatencyMs  float64  `json:"latency_ms"`
	Status     string   `json:"status"` // healthy, unreachable, degraded
}

// ClusterCoordinationStatus aggregates etcd quorum, member health, and leadership.
type ClusterCoordinationStatus struct {
	ClusterID          string       `json:"cluster_id"`
	QuorumHealthy      bool         `json:"quorum_healthy"`
	TotalMembers       int          `json:"total_members"`
	HealthyMembers     int          `json:"healthy_members"`
	QuorumRequired     int          `json:"quorum_required"`
	Members            []EtcdMember `json:"members"`
	CurrentLeader      *LeaderInfo  `json:"current_leader,omitempty"`
	IsControllerLeader bool         `json:"is_controller_leader"`
	CheckedAt          time.Time    `json:"checked_at"`
}

// CoordinationEvent captures distributed coordination transitions and quorum events.
type CoordinationEvent struct {
	ID            uuid.UUID      `json:"id"`
	ClusterID     string         `json:"cluster_id"`
	EventType     string         `json:"event_type"` // leader_elected, leader_resigned, leadership_lost, quorum_lost, quorum_restored, lease_renewed
	LeaderID      string         `json:"leader_id"`
	LeaseID       int64          `json:"lease_id"`
	Term          int64          `json:"term"`
	QuorumHealthy bool           `json:"quorum_healthy"`
	ActiveMembers int            `json:"active_members"`
	TotalMembers  int            `json:"total_members"`
	Message       string         `json:"message"`
	Details       map[string]any `json:"details,omitempty"`
	OccurredAt    time.Time      `json:"occurred_at"`
}

// Config specifies parameters for the distributed coordinator.
type Config struct {
	ClusterID         string        `json:"cluster_id"`
	Endpoints         []string      `json:"endpoints"`
	DialTimeout       time.Duration `json:"dial_timeout"`
	LeaseTTLSeconds   int64         `json:"lease_ttl_seconds"`
	HeartbeatInterval time.Duration `json:"heartbeat_interval"`
	CandidateID       string        `json:"candidate_id"`
}

// DefaultConfig provides default settings for a 3-member etcd cluster.
func DefaultConfig() Config {
	return Config{
		ClusterID:         "recoverx-default",
		Endpoints:         []string{"http://etcd1:2379", "http://etcd2:2379", "http://etcd3:2379"},
		DialTimeout:       3 * time.Second,
		LeaseTTLSeconds:   10,
		HeartbeatInterval: 3 * time.Second,
		CandidateID:       "recoverx-controller-1",
	}
}
