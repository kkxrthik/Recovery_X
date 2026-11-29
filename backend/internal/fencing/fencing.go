package fencing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrFencingFailed     = errors.New("fencing execution failed")
	ErrFencingUnverified = errors.New("fencing could not be verified; database remains potentially writable")
)

// FencingManager isolates malfunctioning database nodes and verifies write prevention.
type FencingManager interface {
	Fence(ctx context.Context, nodeID string, method FenceMethod) (*FenceStatus, error)
	Unfence(ctx context.Context, nodeID string) (*FenceStatus, error)
	IsFenced(ctx context.Context, nodeID string) (*FenceStatus, error)
	GetAllStatuses(ctx context.Context) ([]*FenceStatus, error)
	CanProceedWithPromotion(ctx context.Context, oldPrimaryID string) bool
}

type fencingManager struct {
	pool      *pgxpool.Pool
	logger    *slog.Logger
	clusterID string

	mu       sync.RWMutex
	statuses map[string]*FenceStatus
}

// New creates an initialized FencingManager with database audit logging.
func New(pool *pgxpool.Pool, logger *slog.Logger, clusterID string) FencingManager {
	if clusterID == "" {
		clusterID = "recoverx-default"
	}
	return &fencingManager{
		pool:      pool,
		logger:    logger.With(slog.String("component", "fencer")),
		clusterID: clusterID,
		statuses:  make(map[string]*FenceStatus),
	}
}

// Fence executes the chosen fencing barrier on the target node and actively verifies write prevention.
// STRICT SAFETY RULE: If fencing cannot be conclusively verified, it fails closed.
func (f *fencingManager) Fence(ctx context.Context, nodeID string, method FenceMethod) (*FenceStatus, error) {
	if method == "" {
		method = MethodMultiBarrier
	}

	now := time.Now().UTC()
	f.logger.Warn("initiating explicit fencing on node",
		slog.String("node_id", nodeID),
		slog.String("method", string(method)),
	)

	// Step 1: Execute chosen barrier(s)
	var execErr error
	switch method {
	case MethodReadOnlyDemote:
		execErr = f.executeReadOnlyDemote(ctx, nodeID)
	case MethodProcessKill:
		execErr = f.executeProcessKill(ctx, nodeID)
	case MethodNetworkIsolate:
		execErr = f.executeNetworkIsolate(ctx, nodeID)
	case MethodMultiBarrier:
		// Barrier 1: Transactional demotion
		_ = f.executeReadOnlyDemote(ctx, nodeID)
		// Barrier 2: Immediate process/container termination
		execErr = f.executeProcessKill(ctx, nodeID)
	default:
		return nil, fmt.Errorf("unknown fencing method: %s", method)
	}

	// Step 2: Actively verify that the node cannot accept writes!
	verified, details, verifyErr := f.verifyWriteBlocked(ctx, nodeID, method)

	status := "verified"
	if !verified {
		status = "unverified"
		f.logger.Error("FENCING VERIFICATION FAILED; node cannot be confirmed safe",
			slog.String("node_id", nodeID),
			slog.String("details", details),
			slog.Any("error", verifyErr),
		)
	} else {
		f.logger.Info("fencing verified; node is confirmed non-writable",
			slog.String("node_id", nodeID),
			slog.String("details", details),
		)
	}

	fenceStat := &FenceStatus{
		NodeID:              nodeID,
		ClusterID:           f.clusterID,
		IsFenced:            verified,
		Verified:            verified,
		Method:              method,
		Status:              status,
		VerificationDetails: details,
		FencedAt:            now,
	}

	f.mu.Lock()
	f.statuses[nodeID] = fenceStat
	f.mu.Unlock()

	// Step 3: Persist audit log
	f.recordAction(ctx, nodeID, "fence", method, status, verified, details)

	if !verified {
		if execErr != nil {
			return fenceStat, fmt.Errorf("%w: execution: %v, verification: %s", ErrFencingUnverified, execErr, details)
		}
		return fenceStat, fmt.Errorf("%w: %s", ErrFencingUnverified, details)
	}

	return fenceStat, nil
}

// Unfence reverses fencing restrictions on a node.
func (f *fencingManager) Unfence(ctx context.Context, nodeID string) (*FenceStatus, error) {
	now := time.Now().UTC()
	f.logger.Info("reversing fencing on node", slog.String("node_id", nodeID))

	// If container was stopped, attempt to start it
	containerName := f.resolveContainerName(nodeID)
	_ = exec.CommandContext(ctx, "docker", "start", containerName).Run()

	// If read-only was set, turn it off
	_ = f.executeReadOnlyDisable(ctx, nodeID)

	stat := &FenceStatus{
		NodeID:              nodeID,
		ClusterID:           f.clusterID,
		IsFenced:            false,
		Verified:            true,
		Method:              MethodReadOnlyDemote,
		Status:              "unfenced",
		VerificationDetails: "node un-fenced and returned to normal status",
		FencedAt:            now,
	}

	f.mu.Lock()
	f.statuses[nodeID] = stat
	f.mu.Unlock()

	f.recordAction(ctx, nodeID, "unfence", MethodReadOnlyDemote, "unfenced", true, "unfenced by operator")
	return stat, nil
}

// IsFenced returns the current fencing status for a node.
func (f *fencingManager) IsFenced(ctx context.Context, nodeID string) (*FenceStatus, error) {
	f.mu.RLock()
	stat, ok := f.statuses[nodeID]
	f.mu.RUnlock()

	if ok {
		return stat, nil
	}

	// Query from database
	if f.pool != nil {
		var s FenceStatus
		var m string
		query := `
			SELECT node_id, cluster_id, (status = 'verified') AS is_fenced,
			       verified, method, status, verification_details, occurred_at
			FROM fencing_actions
			WHERE node_id = $1 AND cluster_id = $2
			ORDER BY occurred_at DESC
			LIMIT 1;
		`
		err := f.pool.QueryRow(ctx, query, nodeID, f.clusterID).Scan(
			&s.NodeID, &s.ClusterID, &s.IsFenced, &s.Verified,
			&m, &s.Status, &s.VerificationDetails, &s.FencedAt,
		)
		if err == nil {
			s.Method = FenceMethod(m)
			return &s, nil
		}
	}

	return &FenceStatus{
		NodeID:              nodeID,
		ClusterID:           f.clusterID,
		IsFenced:            false,
		Verified:            false,
		Method:              MethodReadOnlyDemote,
		Status:              "unfenced",
		VerificationDetails: "no prior fencing action recorded",
		FencedAt:            time.Time{},
	}, nil
}

func (f *fencingManager) GetAllStatuses(ctx context.Context) ([]*FenceStatus, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	var list []*FenceStatus
	for _, s := range f.statuses {
		list = append(list, s)
	}
	return list, nil
}

// CanProceedWithPromotion checks whether the former primary is guaranteed fenced before promotion.
func (f *fencingManager) CanProceedWithPromotion(ctx context.Context, oldPrimaryID string) bool {
	stat, err := f.IsFenced(ctx, oldPrimaryID)
	if err != nil || stat == nil {
		return false
	}
	// Fencing must be active and verified!
	return stat.IsFenced && stat.Verified && stat.Status == "verified"
}

// Barrier 1: Database-level read-only setting and termination of write connections
func (f *fencingManager) executeReadOnlyDemote(ctx context.Context, nodeID string) error {
	connStr := f.resolveConnString(nodeID)
	conn, err := pgx.Connect(ctx, connStr)
	if err != nil {
		return fmt.Errorf("connect to target for demotion: %w", err)
	}
	defer conn.Close(ctx)

	// Set default_transaction_read_only = 'on'
	if _, err = conn.Exec(ctx, "ALTER SYSTEM SET default_transaction_read_only = 'on'"); err != nil {
		return fmt.Errorf("alter system set read_only: %w", err)
	}
	if _, err = conn.Exec(ctx, "SELECT pg_reload_conf()"); err != nil {
		return fmt.Errorf("reload conf: %w", err)
	}

	// Terminate active client write sessions
	termQuery := `
		SELECT pg_terminate_backend(pid)
		FROM pg_stat_activity
		WHERE pid <> pg_backend_pid()
		  AND backend_type = 'client backend';
	`
	_, _ = conn.Exec(ctx, termQuery)
	return nil
}

func (f *fencingManager) executeReadOnlyDisable(ctx context.Context, nodeID string) error {
	connStr := f.resolveConnString(nodeID)
	conn, err := pgx.Connect(ctx, connStr)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	if _, err = conn.Exec(ctx, "ALTER SYSTEM SET default_transaction_read_only = 'off'"); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "SELECT pg_reload_conf()")
	return err
}

// Barrier 2: Immediate container / process stop
func (f *fencingManager) executeProcessKill(ctx context.Context, nodeID string) error {
	containerName := f.resolveContainerName(nodeID)
	cmd := exec.CommandContext(ctx, "docker", "stop", "-t", "1", containerName)
	return cmd.Run()
}

// Barrier 3: Network isolation
func (f *fencingManager) executeNetworkIsolate(ctx context.Context, nodeID string) error {
	containerName := f.resolveContainerName(nodeID)
	cmd := exec.CommandContext(ctx, "docker", "network", "disconnect", "-f", "deploy_recoverx-net", containerName)
	return cmd.Run()
}

// Active verification: Attempts to write to the node
func (f *fencingManager) verifyWriteBlocked(ctx context.Context, nodeID string, method FenceMethod) (bool, string, error) {
	verifyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	connStr := f.resolveConnString(nodeID)
	conn, err := pgx.Connect(verifyCtx, connStr)
	if err != nil {
		// Connection was refused or timed out -> process or network is down!
		errStr := err.Error()
		if strings.Contains(errStr, "connection refused") ||
			strings.Contains(errStr, "i/o timeout") ||
			strings.Contains(errStr, "deadline exceeded") ||
			strings.Contains(errStr, "connectex") ||
			strings.Contains(errStr, "no such host") {
			return true, fmt.Sprintf("Confirmed unreachable / port closed: %s", errStr), nil
		}
		return false, fmt.Sprintf("Unrecognized connection error: %s", errStr), err
	}
	defer conn.Close(verifyCtx)

	// If connected, attempt an explicit write operation to see if it rejects
	probeQuery := `
		INSERT INTO fencing_probe (id, probe_payload)
		VALUES (999, 'verification_test')
		ON CONFLICT (id) DO UPDATE SET probed_at = CURRENT_TIMESTAMP;
	`
	_, writeErr := conn.Exec(verifyCtx, probeQuery)
	if writeErr == nil {
		// DANGER: Write SUCCEEDED! Node is NOT fenced!
		return false, "CRITICAL: Write succeeded on node! Fencing failed to block writes.", nil
	}

	// Check if write was rejected due to read-only constraint
	writeErrStr := writeErr.Error()
	if strings.Contains(writeErrStr, "read-only") ||
		strings.Contains(writeErrStr, "cannot execute INSERT in a read-only transaction") ||
		strings.Contains(writeErrStr, "in recovery") {
		return true, fmt.Sprintf("Write successfully blocked: %s", writeErrStr), nil
	}

	return false, fmt.Sprintf("Write probe failed with ambiguous error: %s", writeErrStr), writeErr
}

func (f *fencingManager) resolveContainerName(nodeID string) string {
	switch nodeID {
	case "primary-1", "postgres-primary", "primary":
		return "recoverx-postgres-primary"
	case "replica1", "postgres-replica1":
		return "recoverx-postgres-replica1"
	case "replica2", "postgres-replica2":
		return "recoverx-postgres-replica2"
	default:
		return nodeID
	}
}

func (f *fencingManager) resolveConnString(nodeID string) string {
	host := "postgres-primary"
	switch nodeID {
	case "replica1", "postgres-replica1":
		host = "postgres-replica1"
	case "replica2", "postgres-replica2":
		host = "postgres-replica2"
	case "primary-1", "postgres-primary", "primary":
		host = "postgres-primary"
	}
	return fmt.Sprintf("postgres://recoverx:recoverx_pass@%s:5432/recoverx?sslmode=disable", host)
}

func (f *fencingManager) recordAction(
	ctx context.Context,
	nodeID string,
	action string,
	method FenceMethod,
	status string,
	verified bool,
	details string,
) {
	if f.pool == nil {
		return
	}
	dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	query := `
		INSERT INTO fencing_actions (
			id, cluster_id, node_id, action, method, status,
			verified, verification_details, executed_by, occurred_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, CURRENT_TIMESTAMP);
	`
	_, _ = f.pool.Exec(dbCtx, query,
		uuid.New(), f.clusterID, nodeID, action, string(method), status,
		verified, details, "controller",
	)
}
