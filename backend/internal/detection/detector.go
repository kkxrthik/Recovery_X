package detection

import (
	"context"
	"time"
)

// DetectionResult contains failure detection status and metrics.
type DetectionResult struct {
	NodeID        string    `json:"node_id"`
	SuspectedDown bool      `json:"suspected_down"`
	Confidence    float64   `json:"confidence"`
	Reason        string    `json:"reason,omitempty"`
	DetectedAt    time.Time `json:"detected_at"`
}

// Thresholds defines parameters used for heartbeat-based failure detection.
type Thresholds struct {
	HeartbeatInterval time.Duration `json:"heartbeat_interval"`
	FailoverTimeout   time.Duration `json:"failover_timeout"`
	MaxMissedBeats    int           `json:"max_missed_beats"`
}

// FailureDetector defines the backward-compatible interface for detection components.
type FailureDetector interface {
	Detect(ctx context.Context, nodeID string) (*DetectionResult, error)
	IsAlive(ctx context.Context, nodeID string) (bool, error)
	Thresholds() Thresholds
}
