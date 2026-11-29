# RecoverX — Prompt 4: Failure Detection Engine Specification & Evidence

**Author:** Antigravity Engineering  
**Version:** 1.0.0  
**Cluster ID:** `recoverx-default`  
**Status:** **IMPLEMENTED & VERIFIED**

---

## 1. Architectural Overview

The **RecoverX Failure Detection Engine** provides deterministic, intelligent node health evaluation for a high-availability PostgreSQL cluster. In distributed database clusters, transient network glitches, socket timeouts, and packet resets often trigger catastrophic false-positive failovers (split-brain scenarios). 

RecoverX implements a multi-tier detection algorithm that **strictly separates temporary network anomalies from unrecoverable process crashes**, preventing premature failover while ensuring rapid, reliable recovery tracking.

```
       ┌───────────────────────────────┐
       │   Operator Maintenance Cmd    │
       └───────────────┬───────────────┘
                       │
                       ▼
             ┌───────────────────┐
             │    MAINTENANCE    │
             └─────────┬─────────┘
                       │ Exit Maintenance
                       ▼
 ┌─────────┐  1 Failure   ┌───────────┐  Threshold (>=3) ┌─────────────┐
 │ HEALTHY │ ───────────► │ SUSPECTED │ ───────────────► │ UNAVAILABLE │
 └────▲────┘              └─────┬─────┘                  └──────┬──────┘
      │                         │ Check Success                 │
      │ Check Success           ▼                               │ Check Success
      │ (>=2 probes)      ┌───────────┐                         │ (Probe 1)
      └───────────────────┤RECOVERING │ ◄───────────────────────┘
                          └───────────┘
```

---

## 2. Part A: Node State Management

Every node in the cluster is governed by an isolated, concurrent-safe `StateMachine` ([statemachine.go](file:///c:/Users/DELL/OneDrive/文档/databaserec/backend/internal/detection/statemachine.go)) supporting five standard states:

| State | Semantic Meaning | Allowed Next States |
| :--- | :--- | :--- |
| `HEALTHY` | Node is online, responsive, and accepting traffic within latency limits. | `SUSPECTED`, `MAINTENANCE` |
| `SUSPECTED` | Node failed $\ge 1$ check. Entered probationary window; failover is **forbidden**. | `HEALTHY`, `UNAVAILABLE`, `MAINTENANCE` |
| `UNAVAILABLE` | Consecutive failures reached `UnavailableThreshold` (default 3). Node is confirmed dead. | `RECOVERING`, `MAINTENANCE` |
| `RECOVERING` | Node responded after failure; requires $\ge 2$ consecutive healthy probes to graduate. | `HEALTHY`, `SUSPECTED`, `MAINTENANCE` |
| `MAINTENANCE` | Administratively offline for patching or testing; all failure alerts suppressed. | `RECOVERING` |

### Core Invariant
> **Strict Rule:** A node in `HEALTHY` state can **NEVER** jump directly to `UNAVAILABLE` on a single failed health check. It must transition through `SUSPECTED` until `UnavailableThreshold` consecutive failures are reached.

---

## 3. Part B: Failure Detection Algorithm

The engine executes background polling at configurable intervals:

```go
type Config struct {
    CheckInterval            time.Duration // Default: 3s
    CheckTimeout             time.Duration // Default: 2s
    SuspectThreshold         int           // Default: 1 (HEALTHY -> SUSPECTED)
    UnavailableThreshold     int           // Default: 3 (SUSPECTED -> UNAVAILABLE)
    RecoverySuccessThreshold int           // Default: 2 (RECOVERING -> HEALTHY)
    LatencyWarningThreshold  time.Duration // Default: 500ms
}
```

### Detection Steps:
1. **Concurrent Probe:** Dispatches parallel worker goroutines per cluster node with a strict `CheckTimeout` deadline.
2. **Latency Tracking:** Measures nanosecond-precision connection response times.
3. **Failure Classification:** If an error occurs, the classifier identifies the root cause.
4. **State Machine Processing:** Increments `ConsecutiveFailures` or `ConsecutiveSuccesses`, evaluates thresholds, and updates state.
5. **Event Generation:** On state transition or failure detection, generates a `FailureEvent` with a UUID.
6. **Dual Persistence:**
   - Appends immutable event to `failure_events` table.
   - Updates current telemetry in `node_states` table via PostgreSQL `ON CONFLICT DO UPDATE`.

---

## 4. Part C: Network Failure Classification

The classifier ([classifier.go](file:///c:/Users/DELL/OneDrive/文档/databaserec/backend/internal/detection/classifier.go)) maps network and system errors into 7 categories:

```
                                  Is Node in Maintenance?
                                            │
                                    ┌───────┴───────┐
                               Yes  │               │ No
                                    ▼               │
                            [maintenance]           ▼
                                            Is Error from Local Pool?
                                                    │
                                            ┌───────┴───────┐
                                       Yes  │               │ No
                                            ▼               │
                                   [controller_failure]     ▼
                                                    Is etcd Down?
                                                            │
                                                    ┌───────┴───────┐
                                               Yes  │               │ No
                                                    ▼               │
                                              [etcd_failure]        ▼
                                                            Replication Active on Primary?
                                                                    │
                                                            ┌───────┴───────┐
                                                       Yes  │               │ No
                                                            ▼               │
                                                    [network_partition]     ▼
                                                                    Deadline Exceeded / Timeout?
                                                                            │
                                                                    ┌───────┴───────┐
                                                               Yes  │               │ No
                                                                    ▼               │
                                                           [connection_timeout]     ▼
                                                                            ECONNREFUSED?
                                                                                    │
                                                                            ┌───────┴───────┐
                                                                       Yes  │               │ No
                                                                            ▼               │
                                                                     [process_failure]      ▼
                                                                                  [transient_network]
```

1. **`process_failure` (`ClassProcessCrash`):** TCP dial returns `ECONNREFUSED` or server closed connection unexpectedly.
2. **`connection_timeout` (`ClassConnectionTimeout`):** `context.DeadlineExceeded` or latency $\ge$ timeout.
3. **`transient_network` (`ClassTransientNetwork`):** Single connection drop, `reset by peer`, or temporary socket error.
4. **`controller_failure` (`ClassControllerFailure`):** Local controller resource exhaustion (pool empty, ulimit exceeded).
5. **`etcd_failure` (`ClassEtcdFailure`):** Consensus store unavailable or returning RPC transport errors.
6. **`network_partition` (`ClassNetworkPartition`):** Monitor cannot reach node, but primary confirms replica is actively streaming WAL.
7. **`maintenance` (`ClassMaintenance`):** Operator declared administrative maintenance window.

---

## 5. Part D: Failover Eligibility Signals

The evaluation module ([eligibility.go](file:///c:/Users/DELL/OneDrive/文档/databaserec/backend/internal/detection/eligibility.go)) calculates a multi-factor score ($0.0 - 100.0$) across replicas without triggering failover:

$$\text{Score} = \text{Base}(50) + \text{StateScore} + \text{SyncScore} - \text{LagPenalty} - \text{InterruptionPenalty}$$

| Criteria | Scoring Weight |
| :--- | :--- |
| **State** | `HEALTHY` (+20) \| `RECOVERING` (+10) \| `UNAVAILABLE` (Disqualified, 0.0) |
| **Sync State** | `sync` (+25) \| `potential` (+15) \| `async` (+5) |
| **WAL Replay Lag** | 0 bytes (+10) \| Logarithmic penalty for $>0$ bytes |
| **Interruptions** | $-5$ points per recent interruption in monitoring window |

### Risk Classification:
- **`zero_data_loss`:** Synchronous replica (`sync_state = 'sync'`), streaming active, lag = 0 bytes.
- **`minimal_data_loss`:** Lag $\le 1$ MB and duration $\le 1000$ ms.
- **`potential_data_loss`:** Lag $> 1$ MB and $\le 16$ MB.
- **`ineligible`:** Node unavailable, not streaming, or lag $> 16$ MB.

> **Safety Guarantee:** `PromotionPermitted` is hardcoded to `false` in this stage.

---

## 6. Part E: REST APIs

All endpoints are mounted on `/api` and `/api/v1`:

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/events` | List historical failure and state transition events (supports `?cluster_id=`, `?node_id=`, `?limit=`). |
| `GET` | `/api/events/{id}` | Retrieve details of a specific event by UUID. |
| `GET` | `/api/nodes/{id}/state` | Query node current state, consecutive counters, latency, and configured thresholds. |
| `GET` | `/api/clusters/{id}/failures` | Summary of active node failures, cluster degradation level, and recent alerts. |
| `GET` | `/api/clusters/{id}/failover-eligibility` | Evaluates replica failover readiness and candidate ranking (Part D). |
| `POST` | `/api/nodes/{id}/maintenance` | Toggle administrative maintenance (`{"enabled": true, "reason": "..."}`). |

---

## 7. Real Container Verification Evidence

Live testing was conducted against the running Docker cluster:

### Test 1: Single Failed Health Check
- Command: `docker stop recoverx-postgres-replica2` (observed at cycle 1).
- Result:
  ```json
  {
    "node_id": "replica2",
    "current_state": "SUSPECTED",
    "previous_state": "HEALTHY",
    "consecutive_failures": 1,
    "last_failure_classification": "connection_timeout"
  }
  ```
- **Finding:** Verified that 1 failed check does **NOT** trigger `UNAVAILABLE`.

### Test 2: Multiple Consecutive Failures
- Observed over subsequent 2 cycles ($\ge 3$ consecutive failures).
- Result:
  ```json
  {
    "node_id": "replica2",
    "current_state": "UNAVAILABLE",
    "previous_state": "SUSPECTED",
    "consecutive_failures": 3,
    "last_failure_classification": "connection_timeout"
  }
  ```
- Emitted Event: `state_changed`, severity `CRITICAL`, message: *"Node reached 3 consecutive failures. State changed from SUSPECTED to UNAVAILABLE"*.

### Test 3 & 4: Failover Eligibility During Outage
- Endpoint: `GET /api/clusters/recoverx-default/failover-eligibility`
- Result:
  - `replica2`: Disqualified (`state: UNAVAILABLE`, `is_eligible: false`, `data_loss_exposure: ineligible`, `eligibility_score: 0`).
  - `replica1`: Top candidate (`state: HEALTHY`, `is_eligible: true`, `data_loss_exposure: zero_data_loss`, `eligibility_score: 100.0`).
  - `promotion_permitted`: `false`.

### Test 5: Recovery After Database Restart
- Command: `docker start recoverx-postgres-replica2`
- Probe 1: Transitioned from `UNAVAILABLE` to `RECOVERING` (`consecutive_successes: 1`).
- Probe 2: Transitioned from `RECOVERING` to `HEALTHY` (`consecutive_successes: 2`).
- Emitted Event: `recovery_detected`, severity `INFO`, message: *"Node successfully completed recovery with 2 healthy probes"*.

### Test 6: Administrative Maintenance Mode
- Command: `POST /api/nodes/replica2/maintenance` with `{"enabled": true}`.
- Result: Transitioned to `MAINTENANCE`. All failure events suppressed.
- Exit: `POST /api/nodes/replica2/maintenance` with `{"enabled": false}`.
- Result: Transitioned to `RECOVERING`, passed probation, and returned to `HEALTHY`.

---

## 8. Verification Summary

| Component | Status | Test Coverage |
| :--- | :--- | :--- |
| State Machine (Part A) | **PASSED** | 5 states, strict transition rules, probation thresholds |
| Detection Engine (Part B) | **PASSED** | Periodic checks, consecutive failure tracking, persistence |
| Classification (Part C) | **PASSED** | 7 categories distinguishing crash from network drops |
| Failover Eligibility (Part D) | **PASSED** | Multi-signal ranking, zero data loss guarantee, no promotion |
| API Layer (Part E) | **PASSED** | 6 REST endpoints verified live on port 8080 |
| Automated Tests | **PASSED** | `go test -count=1 ./...` (100% pass rate) |
| Linter & Vet | **PASSED** | `go vet ./...` (0 warnings) |
