# Validation: circuit-breaker-spawn-triage

**Date**: 2026-12-01

## Plan Validation Against Requirements

### AC 1 — parse_error MarkStuck immediately on cap
✅ Task 3 wires `triageFailureGuard.RecordParseError` into `TriggerTriage`; on trip, `MarkStuck(StuckReasonOrphanedTriage)` is called inline, closing the detection-sweep gap. Default cap of 1 means first parse failure triggers MarkStuck.

### AC 2 — pool_saturated hold + chronic durable
✅ Task 3 wires `RecordPoolSaturated`; in-memory hold prevents immediate re-trigger; chronic cap calls `MarkStuck`. Default hold 30m, chronic cap 3 within 2h.

### AC 3 — Configurable thresholds
✅ Task 1 adds `BacklogCircuitBreakerConfig` to `AppConfig` with all thresholds configurable.

### AC 4 — Dequeue pre-write hold
✅ Task 5 applies `holds[itemID]` synchronously before `chargeDequeueSpawnFailure`, closing the brief-window gap.

### AC 5 — Review gate guard
✅ Task 6 adds `RemediationBlocked(StuckReasonAbandonedReview)` check in `respawnReviewGatesWithoutGate`; items without open stuck rows are unaffected (happy path).

### AC 6 — Triage circuit breaker escalation notification
✅ Task 8 defines `notifyTriageCircuitTripped` using existing notification bus with NOTIFICATION_TYPE_ERROR, urgent+important.

### AC 7 — Dequeue park notification unchanged
✅ No changes to `notifyDequeueSpawnParked` in `backlog_service_dequeue_backoff.go`.

### AC 8 — Tests
✅ Task 9 specifies unit tests for `triageFailureGuard`, dequeue pre-write hold, and review gate guard.

### AC 9 — New end_reason value
✅ Task 7 adds `"triage_circuit_tripped"` to `FailureEndReasons`.

### AC 10 — make ci passes
⚠️ Not verified until implementation; plan specifies `make gazelle` and depguard row additions as explicit steps.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| `triageFailureGuard` in-memory state lost on restart allows cap+1 attempts | Low | Low | Durable `StuckReasonOrphanedTriage` row gates post-restart attempts; worst case 1 extra attempt |
| `RemediationBlocked` DB read in reconcile loop adds latency | Low | Low | Single indexed read; batch with `FindOpenStuckStates` if profiling shows contention |
| Dequeue pre-write hold duration shorter than MarkStuck write under load | Low | Medium | Default 15s (generous); configurable |
| parse_error cap=1 too aggressive for one-off JSON formatting glitches | Medium | Medium | Make configurable; document the default rationale |
| New `notifyTriageCircuitTripped` fires too frequently if cap is 1 and triage is retried manually | Medium | Low | Notification is item-scoped; re-notification only on next circuit trip after a success resets the counter |

## Complexity Assessment

- **New files**: 2 (`backlog_service_triage_backoff.go`, `backlog_service_triage_backoff_test.go`)
- **Modified files**: ~6 (`config.go`, `backlog_service_trigger_triage.go`, `backlog_service_dequeue_backoff.go`, `backlog_lifecycle.go`, `background_outcome.go`, `server/dependencies.go`)
- **Estimated backend effort**: 3–4 days (backend only; no proto or UI changes needed)
- **Test effort**: 1 day
- **Total**: ~1 week

## Decision: Proceed

The plan is well-scoped, leverages existing infrastructure (the shared remediation gate, existing notification bus, existing `dequeueSpawnGuard` pattern), and addresses all three identified gaps. The adversarial findings are addressed by design choices (configurable caps, documented restart behavior, fast DB read). No breaking changes to existing behavior.

The only open question is the parse_error notification policy (notify on first trip vs. waiting for exhaustion). **Decision: notify on first trip** since parse errors are non-transient and require human attention. The configurable cap allows the operator to tune this down to 0 immediate-notification items if desired.
