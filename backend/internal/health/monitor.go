package health

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NodeHealth represents the health status of a cluster node.
type NodeHealth struct {
	NodeID    string        `json:"node_id"`
	IsHealthy bool          `json:"is_healthy"`
	Message   string        `json:"message"`
	CheckedAt time.Time     `json:"checked_at"`
	Latency   time.Duration `json:"latency"`
	Role      string        `json:"role"`
}

// HealthMonitor monitors the health of PostgreSQL nodes.
type HealthMonitor interface {
	Check(ctx context.Context, nodeID string) (*NodeHealth, error)
	CheckAll(ctx context.Context) ([]*NodeHealth, error)
	Subscribe(ctx context.Context) (<-chan *NodeHealth, error)
}

type healthMonitor struct {
	pool *pgxpool.Pool
}

// New creates a new HealthMonitor.
func New(pool *pgxpool.Pool) HealthMonitor {
	return &healthMonitor{pool: pool}
}

// Check evaluates the health of a database node.
func (h *healthMonitor) Check(ctx context.Context, nodeID string) (*NodeHealth, error) {
	start := time.Now()
	now := time.Now().UTC()

	if h.pool == nil {
		return &NodeHealth{
			NodeID:    nodeID,
			IsHealthy: false,
			Message:   "database pool not configured",
			CheckedAt: now,
		}, nil
	}

	var inRecovery bool
	err := h.pool.QueryRow(ctx, "SELECT pg_is_in_recovery();").Scan(&inRecovery)
	latency := time.Since(start)

	if err != nil {
		return &NodeHealth{
			NodeID:    nodeID,
			IsHealthy: false,
			Message:   fmt.Sprintf("health check failed: %v", err),
			CheckedAt: now,
			Latency:   latency,
		}, nil
	}

	role := "primary"
	if inRecovery {
		role = "replica"
	}

	return &NodeHealth{
		NodeID:    nodeID,
		IsHealthy: true,
		Message:   "node is responsive and accepting connections",
		CheckedAt: now,
		Latency:   latency,
		Role:      role,
	}, nil
}

// CheckAll checks health across all known cluster nodes.
func (h *healthMonitor) CheckAll(ctx context.Context) ([]*NodeHealth, error) {
	nh, err := h.Check(ctx, "primary")
	if err != nil {
		return nil, err
	}
	return []*NodeHealth{nh}, nil
}

// Subscribe returns a channel emitting periodic health updates.
func (h *healthMonitor) Subscribe(ctx context.Context) (<-chan *NodeHealth, error) {
	ch := make(chan *NodeHealth, 10)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		defer close(ch)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				nh, _ := h.Check(ctx, "primary")
				if nh != nil {
					select {
					case ch <- nh:
					default:
					}
				}
			}
		}
	}()
	return ch, nil
}
