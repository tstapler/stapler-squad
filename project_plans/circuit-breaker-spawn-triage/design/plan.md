# Plan: circuit-breaker-spawn-triage

**Date**: 2026-12-01

## Architecture Decision

Build a **`triageFailureGuard`** in `backlog_service_trigger_triage.go` (or a new `backlog_service_triage_backoff.go`) mirroring the shape of `dequeueSpawnGuard`. The guard is a service-level dependency injected at construction, owned by `BacklogService`. It handles:
1. `parse_error` consecutive-failure counting per item → MarkStuck immediately on cap
2. `pool_saturated` in-memory hold per item → MarkStuck on chronic threshold

Additionally make two targeted fixes:
- **Dequeue gap fix**: hold item in-memory synchronously in `recordDequeueSpawnFailure` before `chargeDequeueSpawnFailure`
- **Review gate fix**: check `RemediationBlocked(StuckReasonAbandonedReview)` in `respawnReviewGatesWithoutGate`

All new thresholds go into a new `BacklogCircuitBreakerConfig` sub-struct in `AppConfig`.

## Implementation Plan

### Task 1: Config — Add `BacklogCircuitBreakerConfig` to `AppConfig`
**File**: `config/config.go` (and `config/config_defaults.go` if defaults live there)
- Add `CircuitBreaker BacklogCircuitBreakerConfig` to the existing backlog config section
- Fields (all with defaults matching the constants currently hardcoded):
  ```go
  type BacklogCircuitBreakerConfig struct {
      TriageParseErrorCap          int           // default 1 (immediate MarkStuck; parse errors are non-transient)
      TriagePoolSaturatedHold      time.Duration // default 30m
      TriagePoolSaturatedCap       int           // default 3 (chronic pool saturation → MarkStuck)
      TriagePoolSaturatedWindow    time.Duration // default 2h
      DequeuePreWriteHoldDuration  time.Duration // default 5s (just enough to outlast the MarkStuck write)
  }
  ```
- Wire config into `BacklogService` construction in `server/dependencies.go`

### Task 2: `triageFailureGuard` — New File
**File**: `server/services/backlogsvc/backlog_service_triage_backoff.go`
- Struct:
  ```go
  type triageFailureGuard struct {
      mu         sync.Mutex
      parseErrs  map[string]int        // itemID → consecutive parse_error count
      satHolds   map[string]time.Time  // itemID → pool_saturated hold expiry
      satCounts  map[string][]time.Time // itemID → timestamps of pool_saturated within window
      cfg        BacklogCircuitBreakerConfig
  }
  ```
- `RecordParseError(itemID string) (tripCircuit bool)`:
  - Increments counter; if counter ≥ `cfg.TriageParseErrorCap`, resets counter, returns true
- `RecordPoolSaturated(itemID string) (holdUntil time.Time, tripCircuit bool)`:
  - Sets `satHolds[itemID] = now + cfg.TriagePoolSaturatedHold`
  - Trims `satCounts[itemID]` to those within window, appends now
  - If `len(satCounts[itemID]) >= cfg.TriagePoolSaturatedCap`, returns tripCircuit=true
  - Otherwise returns holdUntil
- `IsHeld(itemID string) (held bool, until time.Time)`:
  - Returns true if `satHolds[itemID]` is in the future
- `OnTriageSuccess(itemID string)`:
  - Resets parse_error counter and pool_saturated state for the item

### Task 3: Wire Guard into TriggerTriage
**File**: `server/services/backlogsvc/backlog_service_trigger_triage.go`
- After writing `end_reason = "parse_error"` (line 721):
  ```go
  if s.triageGuard.RecordParseError(itemID) {
      _ = s.storage.MarkStuck(ctx, itemID, domain.StuckReasonOrphanedTriage, item.Status, "circuit breaker: consecutive parse_error cap reached")
      s.notifyTriageCircuitTripped(ctx, item)
  }
  ```
- After writing `end_reason = "pool_saturated"` (via `endItemSessionForCallError`):
  - In the existing classification switch, add a case or post-call:
  ```go
  holdUntil, trip := s.triageGuard.RecordPoolSaturated(itemID)
  if trip {
      _ = s.storage.MarkStuck(ctx, itemID, domain.StuckReasonOrphanedTriage, item.Status, "circuit breaker: chronic pool_saturated")
      s.notifyTriageCircuitTripped(ctx, item)
  } else {
      _ = log ...(holdUntil)
  }
  ```
- Before `AutoRespawnTriage` or `MaybeTriggerTriage` in this file, check `s.triageGuard.IsHeld(itemID)` and skip if held
- On successful triage completion: `s.triageGuard.OnTriageSuccess(itemID)`

### Task 4: Wire Guard into AutoRespawnTriage call sites
**File**: `session/backlog/backlog_lifecycle_triage.go`
- `AutoRespawnTriage` is called from `retryOrphanedTriageWithBackoffGate` — already gated by `RemediationDue`; no change needed here
- `AutoRespawnTriage` is also called from `reconcileOrphanedTriageItems` (shutdown respawn) — already guarded by shutdown end_reason check; no change needed

### Task 5: Dequeue Pre-Write Hold Fix
**File**: `server/services/backlogsvc/backlog_service_dequeue_backoff.go`
- In `recordDequeueSpawnFailure`, before the `chargeDequeueSpawnFailure` call:
  ```go
  // Synchronously hold the item in-memory before the durable write,
  // closing the brief window between failure and MarkStuck completion.
  g.mu.Lock()
  g.holds[itemID] = time.Now().Add(cfg.DequeuePreWriteHoldDuration)
  g.mu.Unlock()
  // ... existing chargeDequeueSpawnFailure call ...
  ```
- Add `DequeuePreWriteHoldDuration` to `BacklogCircuitBreakerConfig` wired in Task 1
- This is a targeted addition; the rest of `dequeueSpawnGuard` is unchanged

### Task 6: Review Gate Guard Fix
**File**: `session/backlog/backlog_lifecycle.go`
- In `respawnReviewGatesWithoutGate`, before calling `spawnReviewGate(item)`:
  ```go
  if blocked, _ := s.storage.RemediationBlocked(ctx, item.ID, domain.StuckReasonAbandonedReview); blocked {
      continue // item has an open abandoned_review stuck row that hasn't cleared its backoff
  }
  ```
- `RemediationBlocked` is a fast DB read (no write); safe to call per-item in the reconcile loop
- Items with no open stuck row return `blocked=false` and proceed normally (happy path unchanged)

### Task 7: New `end_reason` Value
**File**: `session/itemlink/background_outcome.go`
- Add `"triage_circuit_tripped"` to `FailureEndReasons`
- Write this reason from `notifyTriageCircuitTripped` or directly from the guard-trip call sites in Task 3

### Task 8: Escalation Notification
**File**: `server/services/backlogsvc/backlog_service_triage_backoff.go` (or `backlog_service_trigger_triage.go`)
- `notifyTriageCircuitTripped(ctx, item)`:
  - Publish to notification bus: `NOTIFICATION_TYPE_ERROR`, `urgent=true`, `important=true`
  - Message: "Auto-triage stopped for «item title»: repeated parse failures (cap reached). Manual review required."
  - Re-use the existing notification event bus used by `notifyDequeueSpawnParked`

### Task 9: Tests
- `backlog_service_triage_backoff_test.go`: unit tests for `triageFailureGuard`
  - parse_error cap: 1 error → no trip; `TriageParseErrorCap` errors → trip + reset
  - pool_saturated hold: first error → held; expiry passes → not held
  - pool_saturated cap: `TriagePoolSaturatedCap` within window → trip
  - success resets all counters
- `backlog_service_dequeue_backoff_test.go`: add test verifying pre-write hold is set before `chargeDequeueSpawnFailure` completes
- `backlog_lifecycle_review_test.go` or integration test: verify `respawnReviewGatesWithoutGate` skips items with open `StuckReasonAbandonedReview` rows

### Task 10: Bazel / Gazelle
- After adding new files: `make gazelle`
- Verify `bazel build --nobuild //...` passes
- Add depguard rows if new leaf packages reference `server/services/backlogsvc` internals

## Adversarial Review Findings and Mitigations

1. **Finding**: `TriageParseErrorCap=1` means the first parse error immediately MarkStucks the item — may be too aggressive if one-off JSON weirdness is possible.
   **Mitigation**: Default 1 is correct per research (parse errors indicate prompt/agent issues, not transient infrastructure). Make it configurable so the owner can tune to 2 or 3 if needed.

2. **Finding**: `triageFailureGuard` is in-memory; state resets on restart. A restart after 2 consecutive parse errors would reset the counter, allowing 1 more attempt before circuit trips.
   **Mitigation**: Acceptable. The durable `StuckReasonOrphanedTriage` row (created on trip) survives restarts and gates all future attempts via `RemediationDue`. The worst case is `cap+1` attempts across a restart. Document this in code comments.

3. **Finding**: Adding `RemediationBlocked` check in `respawnReviewGatesWithoutGate` adds a DB read per review-status item per reconcile tick.
   **Mitigation**: `RemediationBlocked` is a single indexed read by `(item_id, reason, resolved_at IS NULL)`. For typical review-item counts (<<100), this is negligible. If profiling shows contention, batch the lookup with an existing `FindOpenStuckStates` call.

4. **Finding**: The dequeue pre-write hold duration (default 5s) may be shorter than the MarkStuck write's actual latency under load.
   **Mitigation**: Default to 15s (generous) with a configurable override. The hold doesn't need to be exact; it just needs to outlast the worst-case MarkStuck write so `dequeueSpawnBlocks` returns true for any concurrent sweep.

5. **Finding**: New test for review gate guard may need a real ent DB (integration test level).
   **Mitigation**: The existing backlog integration test suite (`backlog_integration_test.go`) already uses an in-memory SQLite ent DB. Place the review gate guard test there.

## Open Questions

- Should `parse_error` immediately escalate to the owner notification on the first trip (cap=1), or should the notification wait for `MarkStuck` + `RemediationDue` exhaustion (days later)? Recommendation: notify immediately on trip since parse_error usually requires a human action.
- Should `pool_saturated` chronic case notify with NOTIFICATION_TYPE_WARNING (not ERROR)? Pool saturation is infrastructure-level, not item-level. Recommendation: WARNING urgency=false for single-item saturation; promote to ERROR only if systemic (≥3 items in the hold window).
