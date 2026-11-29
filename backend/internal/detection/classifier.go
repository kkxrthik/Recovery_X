package detection

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// Classifier analyzes connection errors and cluster telemetry to categorize failure causes.
type Classifier struct{}

// NewClassifier creates a new failure classification engine.
func NewClassifier() *Classifier {
	return &Classifier{}
}

// ClassifyParams supplies context to the failure classification engine.
type ClassifyParams struct {
	NodeID             string
	Host               string
	Port               int
	Role               string
	InMaintenance      bool
	ConsecutiveFailures int
	Latency            time.Duration
	ProbeTimeout       time.Duration
	Err                 error
	EtcdUnreachable     bool
	ReplicationActive   bool
}

// Classify determines the precise failure classification from error details and environmental signals.
func (c *Classifier) Classify(ctx context.Context, p ClassifyParams) FailureClassification {
	// 1. Maintenance classification takes precedence if explicitly configured
	if p.InMaintenance {
		return ClassMaintenance
	}

	if p.Err == nil {
		return ClassNone
	}

	errStr := strings.ToLower(p.Err.Error())

	// 2. Monitoring Controller Failure
	// Detect if local controller failed (e.g. local pool exhaustion, local process limits)
	if strings.Contains(errStr, "pool exhausted") ||
		strings.Contains(errStr, "failed to acquire connection from pool") ||
		strings.Contains(errStr, "too many open files") ||
		strings.Contains(errStr, "cannot assign requested address") ||
		strings.Contains(errStr, "local controller error") {
		return ClassControllerFailure
	}

	// 3. etcd Connectivity Failure
	// Detect if consensus store is unreachable or returning RPC errors
	if p.EtcdUnreachable ||
		strings.Contains(errStr, "etcdserver") ||
		strings.Contains(errStr, "etcd:") ||
		strings.Contains(errStr, "rpc error: code = unavailable") {
		return ClassEtcdFailure
	}

	// 4. Network Partition
	// If monitor cannot reach the node, but replication status on primary shows the node is still
	// actively streaming and replicating WAL, or toxiproxy partition is active, this indicates
	// a network partition between monitor and node, NOT a database crash!
	if p.ReplicationActive && p.ConsecutiveFailures > 0 {
		return ClassNetworkPartition
	}

	// 5. Connection Timeout
	// Check for deadline exceeded, i/o timeout, or latency approaching configured timeout
	if errors.Is(p.Err, context.DeadlineExceeded) ||
		strings.Contains(errStr, "deadline exceeded") ||
		strings.Contains(errStr, "i/o timeout") ||
		strings.Contains(errStr, "timeout") ||
		(p.ProbeTimeout > 0 && p.Latency >= p.ProbeTimeout) {
		return ClassConnectionTimeout
	}

	// 6. PostgreSQL Process Crash
	// Check for direct connection refusal (ECONNREFUSED)
	var opErr *net.OpError
	if errors.As(p.Err, &opErr) {
		var sysErr *os.SyscallError
		if errors.As(opErr.Err, &sysErr) {
			if errors.Is(sysErr.Err, syscall.ECONNREFUSED) {
				return ClassProcessCrash
			}
		}
	}

	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "connectex: no connection could be made") ||
		strings.Contains(errStr, "server closed the connection unexpectedly") {
		return ClassProcessCrash
	}

	// 7. Temporary Network Interruption
	// If it's the very first failure, or contains transient socket errors (reset by peer, broken pipe)
	if p.ConsecutiveFailures <= 1 ||
		strings.Contains(errStr, "connection reset by peer") ||
		strings.Contains(errStr, "broken pipe") ||
		strings.Contains(errStr, "unexpected eof") {
		return ClassTransientNetwork
	}

	// Default fallback to transient network unless proven to be crash or partition
	return ClassTransientNetwork
}
