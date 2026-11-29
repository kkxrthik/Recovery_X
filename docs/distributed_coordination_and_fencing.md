# RecoverX: Distributed Coordination and Verified Fencing Architecture

This document provides a comprehensive operational and architectural guide to RecoverX's **Distributed Coordination and Verifiable Fencing Subsystems**, implemented to guarantee strict single-writer semantics and split-brain prevention across PostgreSQL high-availability topologies.

---

## 1. Executive Summary & Design Principles

In high-availability database architectures, automated failover without rigorous distributed consensus and verifiable node isolation inevitably leads to **split-brain scenarios**: two database instances concurrently believe they are the primary and accept divergent writes. RecoverX enforces three non-negotiable principles:

1. **Distributed Consensus Over Single Points of Failure:** Distributed coordination is governed by a 3-member Raft-backed `etcd` cluster. Controller actions require strict quorum validation ($Q = \lfloor N/2 \rfloor + 1 = 2$).
2. **Lease Expiration is NOT Fencing:** An expired distributed lock or etcd lease only means a controller or agent lost its consensus lease; it provides **zero guarantee** that the underlying PostgreSQL process has ceased accepting client writes.
3. **Verified Fencing (Fail-Closed Promotion):** A node is NEVER considered fenced merely because an isolation command was sent. Fencing is strictly verified via active write probing. If write rejection cannot be verified, automatic promotion is denied (fail-closed).

---

## 2. Distributed Coordination Architecture (etcd v3)

RecoverX employs a dedicated 3-member `etcd` cluster:
- `etcd1` (`recoverx-etcd1:2379`)
- `etcd2` (`recoverx-etcd2:2379`)
- `etcd3` (`recoverx-etcd3:2379`)

### 2.1 Consensus & Leader Election Protocol

Controller instances compete for leadership using atomic etcd Compare-and-Swap (CAS) transactions backed by time-limited leases:

```mermaid
sequenceDiagram
    autonumber
    participant Controller as RecoverX Controller
    participant etcd as etcd Quorum (3 nodes)
    participant DB as Postgres Nodes

    Controller->>etcd: Grant Lease (TTL = 10s)
    etcd-->>Controller: Lease ID (e.g. 924260465194218517)
    Controller->>etcd: Txn: If CreateRevision(/recoverx/leader) == 0 -> Put(/recoverx/leader, ControllerID)
    alt Election Succeeded
        etcd-->>Controller: Commit OK (Acquired Leadership)
        Controller->>Controller: Start Lease KeepAlive Heartbeat
        Controller->>Controller: Monitor etcd Quorum Continuously
    else Key Exists (Another Leader Active)
        etcd-->>Controller: Txn Failed (Standby Mode)
        Controller->>etcd: Watch(/recoverx/leader) for Expiration/Deletion
    end
```

### 2.2 Quorum Validation & Fail-Closed Guardrails

The controller continuously probes each member of the etcd cluster. For a cluster of size $N=3$, the quorum threshold is:
$$\text{Quorum} = \left\lfloor \frac{3}{2} \right\rfloor + 1 = 2$$

- **Single Node Failure ($2/3$ Healthy):** The cluster maintains quorum ($2 \ge 2$). Leader lease renewals succeed with low latency, and coordination operations continue uninterrupted without failover false alarms.
- **Quorum Loss ($<2$ Healthy):** If two or more etcd nodes become unreachable ($1 < 2$), the controller immediately detects quorum loss, forfeits leadership, enters **Fail-Closed Mode**, and logs a `quorum_lost` event to PostgreSQL. In this state, all disruptive coordination actions, promotions, and failovers are hard-blocked.
- **Quorum Restoration:** When etcd nodes recover, the controller validates cluster health, transitions to healthy quorum, re-executes atomic election, and records a `quorum_restored` event.

---

## 3. Multi-Barrier Verifiable Fencing

RecoverX implements a multi-barrier defense-in-depth fencing architecture.

```mermaid
flowchart TD
    A[Initiate Fencing: Node X] --> B{Choose Method}
    B -->|read_only_demote| C1[Execute: ALTER SYSTEM SET default_transaction_read_only = 'on']
    C1 --> C2[Execute: SELECT pg_reload_conf]
    C2 --> C3[Terminate write client sessions via pg_terminate_backend]
    B -->|process_kill| D1[Execute: docker stop / kill -9 node]
    B -->|network_isolate| E1[Execute: docker network disconnect / iptables DROP]
    B -->|multi_barrier| F1[Execute all barriers sequentially]
    
    C3 --> G[Active Verification Probe]
    D1 --> G
    E1 --> G
    F1 --> G

    G --> H{Issue INSERT to fencing_probe}
    H -->|Rejected: Read-Only SQLSTATE 25006| I[Verified: Mark Node Fenced & Verified]
    H -->|Refused: Connection Refused / Timeout| I
    H -->|Write Succeeded!| J[CRITICAL FAILURE: Mark Unverified]
    
    I --> K[CanProceedWithPromotion = TRUE]
    J --> L[CanProceedWithPromotion = FALSE: FAIL-CLOSED]
```

### 3.1 Barrier 1: Database-Level Read-Only Demotion (`read_only_demote`)
1. Executes `ALTER SYSTEM SET default_transaction_read_only = 'on';` as an isolated atomic query.
2. Executes `SELECT pg_reload_conf();` to trigger instant parameter reload across all PostgreSQL worker processes.
3. Issues `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE backend_type = 'client backend'` to immediately sever all existing client write connections.

### 3.2 Barrier 2: Immediate Process / Container Termination (`process_kill`)
Issues immediate container/process shutdown (`docker stop -t 1` or SIGKILL), severing the TCP listening socket and preventing all subsequent query handling.

### 3.3 Barrier 3: Network Isolation (`network_isolate`)
Disconnects the node from the database bridge network or applies packet filter rules (`iptables DROP`), creating a network blackhole while keeping disk storage intact for forensics.

### 3.4 Active Verification Probe (The Gold Standard)
Fencing is never presumed to have worked based solely on shell return codes or API signals. Instead, RecoverX immediately opens a dedicated connection and attempts an active SQL write probe:
```sql
INSERT INTO recoverx.fencing_probe (id, probe_payload)
VALUES (999, 'verification_test')
ON CONFLICT (id) DO UPDATE SET probed_at = CURRENT_TIMESTAMP;
```

- **If the probe fails with `SQLSTATE 25006` (`cannot execute INSERT in a read-only transaction`):** The demotion barrier is verified.
- **If the connection fails with `connection refused` or `i/o timeout`:** The process or network barrier is verified.
- **If the write succeeds:** The system raises a **CRITICAL ALERT**: `fencing could not be verified; database remains potentially writable`. `CanProceedWithPromotion` returns `false`, aborting any planned replica promotion.

---

## 4. API Reference

All coordination and fencing capabilities are exposed via the RecoverX REST API:

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/api/coordination/leader` | Returns current cluster leader ID, lease ID, term, and election timestamp |
| `GET` | `/api/coordination/status` | Returns 3-member etcd health, individual member latencies, and quorum state |
| `GET` | `/api/coordination/events` | Retrieves coordination event history (`leader_elected`, `quorum_lost`, `quorum_restored`) |
| `GET` | `/api/fencing/status` | Returns fencing status and verification proof for all registered nodes |
| `GET` | `/api/fencing/status/{id}` | Returns fencing status and verification proof for a specific node |
| `POST` | `/api/fencing/fence` | Enforces and verifies fencing on a target node (`node_id`, `method`) |
| `POST` | `/api/fencing/unfence` | Safely reverses fencing restrictions, re-enabling writes |

### Example Fencing Request & Response:
```bash
POST /api/fencing/fence
Content-Type: application/json

{
  "node_id": "primary-1",
  "method": "read_only_demote"
}
```

```json
{
  "node_id": "primary-1",
  "cluster_id": "recoverx-default",
  "is_fenced": true,
  "verified": true,
  "method": "read_only_demote",
  "status": "verified",
  "verification_details": "Write successfully blocked: ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)",
  "fenced_at": "2026-11-21T17:18:56.164061713Z"
}
```

---

## 5. Persistence & Audit Trails

All coordination and fencing actions are persisted in PostgreSQL:
1. `recoverx.coordination_events`:
   - Records leader elections, lease renewals, term numbers, member status, and quorum transitions.
2. `recoverx.fencing_actions`:
   - Records each fencing invocation, node target, barrier method, success/failure status, active verification outcome, and execution timestamp.
3. `recoverx.fencing_probe`:
   - Dedicated table targeted by verification probes to safely test write rejection without impacting application data.
