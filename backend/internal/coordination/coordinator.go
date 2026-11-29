package coordination

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	clientv3 "go.etcd.io/etcd/client/v3"
)

var (
	ErrNoLeader       = errors.New("no active leader elected")
	ErrQuorumLost     = errors.New("etcd cluster quorum lost; operations fail-closed")
	ErrNotLeader      = errors.New("current controller is not the cluster leader")
	ErrCampaignFailed = errors.New("failed to acquire leadership lease in etcd")
)

const (
	LeaderKeyPrefix = "/recoverx/leader"
	ElectionKey     = "/recoverx/election"
)

// Coordinator manages distributed leader election, quorum validation, and leases.
type Coordinator interface {
	Start(ctx context.Context) error
	Stop() error
	Campaign(ctx context.Context, candidateID string) error
	Resign(ctx context.Context) error
	GetLeader(ctx context.Context) (*LeaderInfo, error)
	GetStatus(ctx context.Context) (*ClusterCoordinationStatus, error)
	GetEvents(ctx context.Context, limit int) ([]*CoordinationEvent, error)
	IsLeader() bool
	HasQuorum() bool
}

type coordinator struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
	cfg    Config

	cli    *clientv3.Client
	cliErr error

	mu             sync.RWMutex
	currentLeader  *LeaderInfo
	isLeader       bool
	hasQuorum      bool
	currentTerm    int64
	activeLeaseID  clientv3.LeaseID
	leaseCancel    context.CancelFunc
	recentEvents   []*CoordinationEvent
	membersStatus  []EtcdMember
	lastQuorumStat bool

	stopCh  chan struct{}
	running bool
}

// New creates a new distributed Coordinator backed by etcd and PostgreSQL persistence.
func New(
	pool *pgxpool.Pool,
	logger *slog.Logger,
	cfg *Config,
) Coordinator {
	c := DefaultConfig()
	if cfg != nil {
		c = *cfg
	}

	return &coordinator{
		pool:          pool,
		logger:        logger.With(slog.String("component", "coordinator")),
		cfg:           c,
		recentEvents:  make([]*CoordinationEvent, 0, 100),
		hasQuorum:     true,
		lastQuorumStat: true,
		stopCh:        make(chan struct{}),
	}
}

// Start connects to etcd, validates quorum, and launches the election & health loops.
func (c *coordinator) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return nil
	}
	c.running = true
	c.mu.Unlock()

	c.logger.Info("starting distributed coordinator",
		slog.String("cluster_id", c.cfg.ClusterID),
		slog.String("candidate_id", c.cfg.CandidateID),
		slog.Any("endpoints", c.cfg.Endpoints),
		slog.Int64("lease_ttl_sec", c.cfg.LeaseTTLSeconds),
	)

	// Attempt etcd client initialization
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   c.cfg.Endpoints,
		DialTimeout: c.cfg.DialTimeout,
	})
	if err != nil {
		c.logger.Warn("could not connect to etcd immediately; will retry in background", slog.Any("error", err))
		c.cliErr = err
	} else {
		c.cli = cli
	}

	// Initial health and leadership assessment
	c.checkQuorumAndHealth(ctx)

	go c.runHealthLoop(ctx)
	go c.runElectionLoop(ctx)

	return nil
}

// Stop revokes any active leadership lease and shuts down background loops.
func (c *coordinator) Stop() error {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return nil
	}
	c.running = false
	close(c.stopCh)
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_ = c.Resign(ctx)

	if c.cli != nil {
		_ = c.cli.Close()
	}

	c.logger.Info("distributed coordinator stopped")
	return nil
}

func (c *coordinator) runHealthLoop(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-c.stopCh:
			return
		case <-ticker.C:
			c.checkQuorumAndHealth(ctx)
		}
	}
}

func (c *coordinator) checkQuorumAndHealth(ctx context.Context) {
	// Reconnect etcd client if needed
	if c.cli == nil {
		cli, err := clientv3.New(clientv3.Config{
			Endpoints:   c.cfg.Endpoints,
			DialTimeout: c.cfg.DialTimeout,
		})
		if err == nil {
			c.cli = cli
			c.cliErr = nil
		} else {
			c.updateQuorumStatus(false, nil)
			return
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, c.cfg.DialTimeout)
	defer cancel()

	var members []EtcdMember
	healthyCount := 0

	// Probe each endpoint
	for i, ep := range c.cfg.Endpoints {
		start := time.Now()
		hostPort := ep
		if idx := strings.Index(hostPort, "://"); idx != -1 {
			hostPort = hostPort[idx+3:]
		}

		dialer := net.Dialer{Timeout: 1 * time.Second}
		conn, err := dialer.DialContext(probeCtx, "tcp", hostPort)
		latency := time.Since(start)
		latencyMs := float64(latency.Microseconds()) / 1000.0

		isHealthy := err == nil
		status := "healthy"
		if !isHealthy {
			status = "unreachable"
		} else {
			_ = conn.Close()
			healthyCount++
		}

		members = append(members, EtcdMember{
			ID:         fmt.Sprintf("member-%d", i+1),
			Name:       fmt.Sprintf("etcd%d", i+1),
			ClientURLs: []string{ep},
			IsHealthy:  isHealthy,
			LatencyMs:  latencyMs,
			Status:     status,
		})
	}

	total := len(c.cfg.Endpoints)
	requiredQuorum := (total / 2) + 1
	hasQuorum := healthyCount >= requiredQuorum

	c.updateQuorumStatus(hasQuorum, members)
}

func (c *coordinator) updateQuorumStatus(hasQuorum bool, members []EtcdMember) {
	c.mu.Lock()
	prevQuorum := c.lastQuorumStat
	c.hasQuorum = hasQuorum
	c.lastQuorumStat = hasQuorum
	c.membersStatus = members
	wasLeader := c.isLeader
	c.mu.Unlock()

	if prevQuorum && !hasQuorum {
		// Quorum was LOST! Must fail-closed immediately!
		c.logger.Error("etcd quorum LOST; failing closed and revoking leadership decisions",
			slog.Int("total_members", len(c.cfg.Endpoints)),
		)

		if wasLeader {
			c.mu.Lock()
			c.isLeader = false
			c.currentLeader = nil
			if c.leaseCancel != nil {
				c.leaseCancel()
			}
			c.mu.Unlock()
		}

		c.recordEvent(context.Background(), &CoordinationEvent{
			ID:            uuid.New(),
			ClusterID:     c.cfg.ClusterID,
			EventType:     "quorum_lost",
			LeaderID:      "",
			QuorumHealthy: false,
			ActiveMembers: 0,
			TotalMembers:  len(c.cfg.Endpoints),
			Message:       "etcd cluster quorum lost; coordinator entered fail-closed mode",
			OccurredAt:    time.Now().UTC(),
		})

	} else if !prevQuorum && hasQuorum {
		// Quorum restored
		c.logger.Info("etcd quorum restored; resuming coordination capabilities")
		c.recordEvent(context.Background(), &CoordinationEvent{
			ID:            uuid.New(),
			ClusterID:     c.cfg.ClusterID,
			EventType:     "quorum_restored",
			LeaderID:      "",
			QuorumHealthy: true,
			ActiveMembers: len(members),
			TotalMembers:  len(c.cfg.Endpoints),
			Message:       "etcd cluster quorum restored",
			OccurredAt:    time.Now().UTC(),
		})
	}
}

func (c *coordinator) runElectionLoop(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-c.stopCh:
			return
		case <-ticker.C:
			if c.HasQuorum() && !c.IsLeader() {
				_ = c.Campaign(ctx, c.cfg.CandidateID)
			}
		}
	}
}

// Campaign attempts to acquire an etcd lease and claim leadership for the candidate.
func (c *coordinator) Campaign(ctx context.Context, candidateID string) error {
	if !c.HasQuorum() {
		return ErrQuorumLost
	}

	if c.cli == nil {
		return errors.New("etcd client not available")
	}

	c.mu.Lock()
	if c.isLeader {
		c.mu.Unlock()
		return nil // Already leader
	}
	c.mu.Unlock()

	campaignCtx, cancel := context.WithTimeout(ctx, c.cfg.DialTimeout)
	defer cancel()

	// 1. Grant a lease with configured TTL
	lease, err := c.cli.Grant(campaignCtx, c.cfg.LeaseTTLSeconds)
	if err != nil {
		return fmt.Errorf("grant lease: %w", err)
	}

	c.mu.Lock()
	term := c.currentTerm + 1
	c.currentTerm = term
	c.mu.Unlock()

	now := time.Now().UTC()
	info := LeaderInfo{
		LeaderID:   candidateID,
		LeaseID:    int64(lease.ID),
		Term:       term,
		ElectedAt:  now,
		ExpiresAt:  now.Add(time.Duration(c.cfg.LeaseTTLSeconds) * time.Second),
		TTLSeconds: c.cfg.LeaseTTLSeconds,
		IsLeader:   true,
	}

	data, _ := json.Marshal(info)

	// 2. Atomic Compare-And-Swap (CAS) Txn in etcd:
	// If /recoverx/leader createRevision == 0 (key doesn't exist), then Put key with lease!
	txn := c.cli.Txn(campaignCtx).
		If(clientv3.Compare(clientv3.CreateRevision(LeaderKeyPrefix), "=", 0)).
		Then(clientv3.OpPut(LeaderKeyPrefix, string(data), clientv3.WithLease(lease.ID))).
		Else(clientv3.OpGet(LeaderKeyPrefix))

	txnResp, err := txn.Commit()
	if err != nil {
		_, _ = c.cli.Revoke(campaignCtx, lease.ID)
		return fmt.Errorf("commit leader txn: %w", err)
	}

	if !txnResp.Succeeded {
		// Another controller holds the leader key
		_, _ = c.cli.Revoke(campaignCtx, lease.ID)
		if len(txnResp.Responses) > 0 {
			getResp := txnResp.Responses[0].GetResponseRange()
			if getResp != nil && len(getResp.Kvs) > 0 {
				var existing LeaderInfo
				if err := json.Unmarshal(getResp.Kvs[0].Value, &existing); err == nil {
					c.mu.Lock()
					existing.IsLeader = (existing.LeaderID == c.cfg.CandidateID)
					c.currentLeader = &existing
					c.isLeader = existing.IsLeader
					c.mu.Unlock()
				}
			}
		}
		return ErrCampaignFailed
	}

	// Leadership won! Launch background keepalive channel
	keepAliveCtx, keepAliveCancel := context.WithCancel(context.Background())
	keepAliveCh, err := c.cli.KeepAlive(keepAliveCtx, lease.ID)
	if err != nil {
		keepAliveCancel()
		_, _ = c.cli.Revoke(campaignCtx, lease.ID)
		return fmt.Errorf("keepalive: %w", err)
	}

	c.mu.Lock()
	c.activeLeaseID = lease.ID
	c.leaseCancel = keepAliveCancel
	c.currentLeader = &info
	c.isLeader = true
	c.mu.Unlock()

	c.logger.Info("won etcd leader election",
		slog.String("leader_id", candidateID),
		slog.Int64("lease_id", int64(lease.ID)),
		slog.Int64("term", term),
	)

	c.recordEvent(ctx, &CoordinationEvent{
		ID:            uuid.New(),
		ClusterID:     c.cfg.ClusterID,
		EventType:     "leader_elected",
		LeaderID:      candidateID,
		LeaseID:       int64(lease.ID),
		Term:          term,
		QuorumHealthy: true,
		ActiveMembers: len(c.cfg.Endpoints),
		TotalMembers:  len(c.cfg.Endpoints),
		Message:       fmt.Sprintf("Controller %s elected leader on term %d (lease: %d)", candidateID, term, lease.ID),
		OccurredAt:    now,
	})

	// Background loop monitoring lease keepalive stream
	go func() {
		for {
			select {
			case <-keepAliveCtx.Done():
				return
			case ka, ok := <-keepAliveCh:
				if !ok || ka == nil {
					// Lease expired or broken
					c.logger.Warn("etcd leadership lease expired or stream severed")
					c.mu.Lock()
					c.isLeader = false
					c.currentLeader = nil
					c.mu.Unlock()

					c.recordEvent(context.Background(), &CoordinationEvent{
						ID:            uuid.New(),
						ClusterID:     c.cfg.ClusterID,
						EventType:     "leadership_lost",
						LeaderID:      candidateID,
						LeaseID:       int64(lease.ID),
						Term:          term,
						QuorumHealthy: c.HasQuorum(),
						Message:       "Leadership lease expired; stepped down as cluster leader",
						OccurredAt:    time.Now().UTC(),
					})
					return
				}
			}
		}
	}()

	return nil
}

// Resign relinquishes leadership, deletes the leader key, and revokes the etcd lease.
func (c *coordinator) Resign(ctx context.Context) error {
	c.mu.Lock()
	if !c.isLeader {
		c.mu.Unlock()
		return nil
	}

	leaseID := c.activeLeaseID
	cancel := c.leaseCancel
	leaderID := c.cfg.CandidateID
	term := c.currentTerm

	c.isLeader = false
	c.currentLeader = nil
	c.activeLeaseID = 0
	c.leaseCancel = nil
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if c.cli != nil && leaseID != 0 {
		resignCtx, rCancel := context.WithTimeout(ctx, c.cfg.DialTimeout)
		defer rCancel()
		_, _ = c.cli.Delete(resignCtx, LeaderKeyPrefix)
		_, _ = c.cli.Revoke(resignCtx, leaseID)
	}

	c.logger.Info("resigned cluster leadership", slog.String("candidate_id", leaderID))

	c.recordEvent(ctx, &CoordinationEvent{
		ID:            uuid.New(),
		ClusterID:     c.cfg.ClusterID,
		EventType:     "leader_resigned",
		LeaderID:      leaderID,
		LeaseID:       int64(leaseID),
		Term:          term,
		QuorumHealthy: c.HasQuorum(),
		Message:       fmt.Sprintf("Leader %s voluntarily resigned leadership", leaderID),
		OccurredAt:    time.Now().UTC(),
	})

	return nil
}

// GetLeader returns the currently elected leader info from etcd or local cache.
func (c *coordinator) GetLeader(ctx context.Context) (*LeaderInfo, error) {
	c.mu.RLock()
	if c.currentLeader != nil {
		info := *c.currentLeader
		c.mu.RUnlock()
		return &info, nil
	}
	c.mu.RUnlock()

	if c.cli == nil {
		return nil, ErrNoLeader
	}

	getCtx, cancel := context.WithTimeout(ctx, c.cfg.DialTimeout)
	defer cancel()

	resp, err := c.cli.Get(getCtx, LeaderKeyPrefix)
	if err != nil {
		return nil, err
	}

	if len(resp.Kvs) == 0 {
		return nil, ErrNoLeader
	}

	var leader LeaderInfo
	if err := json.Unmarshal(resp.Kvs[0].Value, &leader); err != nil {
		return nil, err
	}

	c.mu.Lock()
	leader.IsLeader = (leader.LeaderID == c.cfg.CandidateID)
	c.currentLeader = &leader
	c.isLeader = leader.IsLeader
	c.mu.Unlock()

	return &leader, nil
}

// GetStatus returns the complete health of etcd members, quorum status, and leadership.
func (c *coordinator) GetStatus(ctx context.Context) (*ClusterCoordinationStatus, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	total := len(c.cfg.Endpoints)
	requiredQuorum := (total / 2) + 1
	healthyCount := 0
	for _, m := range c.membersStatus {
		if m.IsHealthy {
			healthyCount++
		}
	}

	return &ClusterCoordinationStatus{
		ClusterID:          c.cfg.ClusterID,
		QuorumHealthy:      c.hasQuorum,
		TotalMembers:       total,
		HealthyMembers:     healthyCount,
		QuorumRequired:     requiredQuorum,
		Members:            c.membersStatus,
		CurrentLeader:      c.currentLeader,
		IsControllerLeader: c.isLeader,
		CheckedAt:          time.Now().UTC(),
	}, nil
}

func (c *coordinator) GetEvents(ctx context.Context, limit int) ([]*CoordinationEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	if c.pool == nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		res := make([]*CoordinationEvent, len(c.recentEvents))
		copy(res, c.recentEvents)
		return res, nil
	}

	query := `
		SELECT id, cluster_id, event_type, leader_id, lease_id, term,
		       quorum_healthy, active_members, total_members, message, details, occurred_at
		FROM coordination_events
		WHERE cluster_id = $1
		ORDER BY occurred_at DESC
		LIMIT $2;
	`
	rows, err := c.pool.Query(ctx, query, c.cfg.ClusterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []*CoordinationEvent
	for rows.Next() {
		var ev CoordinationEvent
		var detailsJSON []byte
		if err := rows.Scan(
			&ev.ID, &ev.ClusterID, &ev.EventType, &ev.LeaderID, &ev.LeaseID, &ev.Term,
			&ev.QuorumHealthy, &ev.ActiveMembers, &ev.TotalMembers, &ev.Message,
			&detailsJSON, &ev.OccurredAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(detailsJSON, &ev.Details)
		events = append(events, &ev)
	}

	return events, nil
}

func (c *coordinator) IsLeader() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.isLeader && c.hasQuorum
}

func (c *coordinator) HasQuorum() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hasQuorum
}

func (c *coordinator) recordEvent(ctx context.Context, ev *CoordinationEvent) {
	c.mu.Lock()
	c.recentEvents = append(c.recentEvents, ev)
	if len(c.recentEvents) > 100 {
		c.recentEvents = c.recentEvents[len(c.recentEvents)-100:]
	}
	c.mu.Unlock()

	if c.pool == nil || ev == nil {
		return
	}

	dbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	detailsJSON, _ := json.Marshal(ev.Details)
	query := `
		INSERT INTO coordination_events (
			id, cluster_id, event_type, leader_id, lease_id, term,
			quorum_healthy, active_members, total_members, message, details, occurred_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);
	`
	_, _ = c.pool.Exec(dbCtx, query,
		ev.ID, ev.ClusterID, ev.EventType, ev.LeaderID, ev.LeaseID, ev.Term,
		ev.QuorumHealthy, ev.ActiveMembers, ev.TotalMembers, ev.Message,
		detailsJSON, ev.OccurredAt,
	)
}
