package fencing

import (
	"time"

	"github.com/google/uuid"
)

// FenceMethod identifies the mechanism used to isolate a database node.
type FenceMethod string

const (
	MethodReadOnlyDemote FenceMethod = "read_only_demote" // Database-level write block & session termination
	MethodProcessKill    FenceMethod = "process_kill"      // Process/container immediate termination
	MethodNetworkIsolate FenceMethod = "network_isolate"   // Network partition / bridge disconnection
	MethodMultiBarrier   FenceMethod = "multi_barrier"     // Demote + process termination
)

// FenceStatus describes the verified fencing state of a cluster node.
type FenceStatus struct {
	NodeID              string      `json:"node_id"`
	ClusterID           string      `json:"cluster_id"`
	IsFenced            bool        `json:"is_fenced"`
	Verified            bool        `json:"verified"`             // Strictly true only if write rejection confirmed
	Method              FenceMethod `json:"method"`
	Status              string      `json:"status"`             // initiated, verified, failed, unverified
	VerificationDetails string      `json:"verification_details"`
	FencedAt            time.Time   `json:"fenced_at"`
}

// FencingAction captures an individual fencing or unfencing operation audit record.
type FencingAction struct {
	ID                  uuid.UUID   `json:"id"`
	ClusterID           string      `json:"cluster_id"`
	NodeID              string      `json:"node_id"`
	Action              string      `json:"action"` // fence, unfence
	Method              FenceMethod `json:"method"`
	Status              string      `json:"status"` // initiated, verified, failed
	Verified            bool        `json:"verified"`
	VerificationDetails string      `json:"verification_details"`
	ExecutedBy          string      `json:"executed_by"`
	OccurredAt          time.Time   `json:"occurred_at"`
}

// FencingRequest represents the payload for POST /api/fencing/fence.
type FencingRequest struct {
	NodeID string      `json:"node_id"`
	Method FenceMethod `json:"method,omitempty"`
	Reason string      `json:"reason,omitempty"`
}
