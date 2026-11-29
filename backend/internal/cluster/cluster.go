package cluster

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrPrimaryNotFound = errors.New("primary node not found")
	ErrNoPool          = errors.New("database pool is nil")
)

// NodeRole represents the role of a cluster node.
type NodeRole string

const (
	RolePrimary NodeRole = "primary"
	RoleReplica NodeRole = "replica"
	RoleUnknown NodeRole = "unknown"
)

// Node represents a PostgreSQL cluster node.
type Node struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      NodeRole `json:"role"`
	Host      string   `json:"host"`
	Port      int      `json:"port"`
	Status    string   `json:"status"` // healthy, degraded, unreachable
	SyncState string   `json:"sync_state,omitempty"`
}

// Topology describes the cluster layout and health summary.
type Topology struct {
	Primary  *Node   `json:"primary"`
	Replicas []*Node `json:"replicas"`
	Total    int     `json:"total"`
}

// ClusterManager manages cluster topology discovery and node states.
type ClusterManager interface {
	GetNodes(ctx context.Context) ([]*Node, error)
	GetPrimary(ctx context.Context) (*Node, error)
	GetTopology(ctx context.Context) (*Topology, error)
}

type clusterManager struct {
	pool        *pgxpool.Pool
	primaryHost string
	primaryPort int
}

// New creates a new ClusterManager instance.
func New(pool *pgxpool.Pool, primaryHost string, primaryPort int) ClusterManager {
	if primaryHost == "" {
		primaryHost = "postgres-primary"
	}
	if primaryPort == 0 {
		primaryPort = 5432
	}
	return &clusterManager{
		pool:        pool,
		primaryHost: primaryHost,
		primaryPort: primaryPort,
	}
}

// GetNodes returns all cluster nodes discovered dynamically or configured in cluster.
func (c *clusterManager) GetNodes(ctx context.Context) ([]*Node, error) {
	topo, err := c.GetTopology(ctx)
	if err != nil {
		return nil, err
	}

	nodes := make([]*Node, 0, topo.Total)
	if topo.Primary != nil {
		nodes = append(nodes, topo.Primary)
	}
	nodes = append(nodes, topo.Replicas...)
	return nodes, nil
}

// GetPrimary returns the current primary node.
func (c *clusterManager) GetPrimary(ctx context.Context) (*Node, error) {
	topo, err := c.GetTopology(ctx)
	if err != nil {
		return nil, err
	}
	if topo.Primary == nil {
		return nil, ErrPrimaryNotFound
	}
	return topo.Primary, nil
}

// GetTopology inspects the connected database to construct the live cluster topology.
func (c *clusterManager) GetTopology(ctx context.Context) (*Topology, error) {
	primaryNode := &Node{
		ID:     "primary-1",
		Name:   "postgres-primary",
		Role:   RolePrimary,
		Host:   c.primaryHost,
		Port:   c.primaryPort,
		Status: "healthy",
	}

	if c.pool == nil {
		// Static topology fallback if database pool is offline
		replicas := []*Node{
			{ID: "replica-1", Name: "postgres-replica1", Role: RoleReplica, Host: "postgres-replica1", Port: 5432, Status: "unknown"},
			{ID: "replica-2", Name: "postgres-replica2", Role: RoleReplica, Host: "postgres-replica2", Port: 5432, Status: "unknown"},
		}
		return &Topology{
			Primary:  primaryNode,
			Replicas: replicas,
			Total:    3,
		}, nil
	}

	var inRecovery bool
	err := c.pool.QueryRow(ctx, "SELECT pg_is_in_recovery();").Scan(&inRecovery)
	if err != nil {
		primaryNode.Status = "unreachable"
		return nil, fmt.Errorf("check recovery status: %w", err)
	}

	if inRecovery {
		primaryNode.Role = RoleReplica
		primaryNode.Status = "standby_promoted_check"
	}

	// Query connected streaming replicas from pg_stat_replication
	query := `
		SELECT
			COALESCE(application_name, ''),
			COALESCE(client_addr::text, ''),
			COALESCE(sync_state, 'async'),
			state
		FROM pg_stat_replication;
	`
	rows, err := c.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query pg_stat_replication: %w", err)
	}
	defer rows.Close()

	var replicas []*Node
	foundReplica1 := false
	foundReplica2 := false

	for rows.Next() {
		var appName, clientAddr, syncState, state string
		if err := rows.Scan(&appName, &clientAddr, &syncState, &state); err != nil {
			return nil, fmt.Errorf("scan replication row: %w", err)
		}

		status := "healthy"
		if state != "streaming" {
			status = "degraded"
		}

		nodeName := appName
		if nodeName == "" {
			nodeName = clientAddr
		}

		if strings.Contains(nodeName, "replica1") {
			foundReplica1 = true
		} else if strings.Contains(nodeName, "replica2") {
			foundReplica2 = true
		}

		replicas = append(replicas, &Node{
			ID:        nodeName,
			Name:      nodeName,
			Role:      RoleReplica,
			Host:      clientAddr,
			Port:      5432,
			Status:    status,
			SyncState: syncState,
		})
	}

	// If a configured replica is not currently connected, mark it as disconnected
	if !foundReplica1 {
		replicas = append(replicas, &Node{
			ID:        "replica1",
			Name:      "postgres-replica1",
			Role:      RoleReplica,
			Host:      "postgres-replica1",
			Port:      5432,
			Status:    "disconnected",
			SyncState: "none",
		})
	}
	if !foundReplica2 {
		replicas = append(replicas, &Node{
			ID:        "replica2",
			Name:      "postgres-replica2",
			Role:      RoleReplica,
			Host:      "postgres-replica2",
			Port:      5432,
			Status:    "disconnected",
			SyncState: "none",
		})
	}

	return &Topology{
		Primary:  primaryNode,
		Replicas: replicas,
		Total:    1 + len(replicas),
	}, nil
}
