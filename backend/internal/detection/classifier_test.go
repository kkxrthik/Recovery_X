package detection

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestClassifier_Classify(t *testing.T) {
	c := NewClassifier()
	ctx := context.Background()

	// 1. Maintenance
	res := c.Classify(ctx, ClassifyParams{
		InMaintenance: true,
		Err:           errors.New("connection refused"),
	})
	if res != ClassMaintenance {
		t.Errorf("expected ClassMaintenance, got %s", res)
	}

	// 2. Controller failure
	res = c.Classify(ctx, ClassifyParams{
		Err: errors.New("connection pool exhausted: cannot acquire connection"),
	})
	if res != ClassControllerFailure {
		t.Errorf("expected ClassControllerFailure, got %s", res)
	}

	// 3. etcd failure
	res = c.Classify(ctx, ClassifyParams{
		EtcdUnreachable: true,
		Err:             errors.New("etcdserver: leader lost"),
	})
	if res != ClassEtcdFailure {
		t.Errorf("expected ClassEtcdFailure, got %s", res)
	}

	// 4. Network partition (Replication active on primary while monitor can't connect)
	res = c.Classify(ctx, ClassifyParams{
		ConsecutiveFailures: 2,
		ReplicationActive:   true,
		Err:                 errors.New("i/o timeout"),
	})
	if res != ClassNetworkPartition {
		t.Errorf("expected ClassNetworkPartition, got %s", res)
	}

	// 5. Connection timeout
	res = c.Classify(ctx, ClassifyParams{
		Latency:      2500 * time.Millisecond,
		ProbeTimeout: 2000 * time.Millisecond,
		Err:          context.DeadlineExceeded,
	})
	if res != ClassConnectionTimeout {
		t.Errorf("expected ClassConnectionTimeout, got %s", res)
	}

	// 6. PostgreSQL Process Crash (ECONNREFUSED)
	sysErr := &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}
	netErr := &net.OpError{Op: "dial", Net: "tcp", Err: sysErr}
	res = c.Classify(ctx, ClassifyParams{
		Err: netErr,
	})
	if res != ClassProcessCrash {
		t.Errorf("expected ClassProcessCrash, got %s", res)
	}

	// 7. Transient network (1st failure)
	res = c.Classify(ctx, ClassifyParams{
		ConsecutiveFailures: 1,
		Err:                 errors.New("connection reset by peer"),
	})
	if res != ClassTransientNetwork {
		t.Errorf("expected ClassTransientNetwork, got %s", res)
	}
}
