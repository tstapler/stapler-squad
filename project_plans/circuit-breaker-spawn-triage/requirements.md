# Requirements: circuit-breaker-spawn-triage

**Date**: 2026-12-01
**Source**: Backlog item `e8266cdd-a9d6-4ab4-98cc-2b0d1622eaf8`
**Type**: feature — adds per-failure-type circuit breakers to dequeue, triage, and review spawn paths
**Complexity**: 3 — touches session lifecycle, existing backoff infrastructure, config, notifications, and three distinct spawn paths

## Problem Statement

Dequeue and triage loops retry without a bounded breaker. 30-day data to 2026-11-19:
- **triage parse_error**: 17 of 75 ended triage sessions — items re-queued for triage immediately after parse failure with no backoff gate
- **pool_saturated**: 7 of 75 ended triage sessions — same gap; re-trigger not held
- **spawn_failed episodes**: averaged 103h open (4 episodes) — dequeue circuit breaker exists but has known gaps (in-memory state lost on restart, brief window between failure and durable-ladder entry)
- **thrash:dequeue_spawn_failed**: 753 events in the 30-day window — rapid ready↔in_progress flips from repeated failed spawn attempts

PR #1516's dequeue spawn backoff (`backlog_service_dequeue_backoff.go`) covers PR-fix work-session spawns, but:
1. The triage spawn path has no per-failure-type gate on `parse_error` or `pool_saturated` — the orphaned_triage backoff only engages after the periodic detection sweep creates a `StuckReasonOrphanedTriage` row; rapid re-triggers between the failure and first sweep tick are ungated.
2. The review gate respawn path (`respawnReviewGatesWithoutGate`) has no per-item backoff; only system-wide concurrency (`reviewSem`) prevents fan-out.
3. The existing dequeue backoff exposes a brief window between spawn failure and durable-ladder entry where another claim can proceed.

## Success Metrics

- triage `parse_error` and `pool_saturated` back-to-back re-trigger rate drops to ≤1 immediate retry (then gated)
- `thrash:dequeue_spawn_failed` monthly event count drops by ≥80% from the 753 baseline
- `spawn_failed` episode median open time drops from 103h (operator must notice and restart) toward the 24–72h automated-backoff cap
- Zero regression on the existing spawn_failed durable-ladder happy path (items self-recover after the first gate clears)

## Scope

**In scope:**
1. Triage spawn circuit breaker: per-failure-type gate for `parse_error` (consecutive limit → escalate) and `pool_saturated` (short in-memory hold, then escalate), applied at `TriggerTriage`/`AutoRespawnTriage` call sites
2. Dequeue spawn gap fix: apply an immediate in-memory hold on ANY real failure before the durable write completes, closing the brief window in `chargeDequeueSpawnFailure`
3. Review gate respawn gate: route `respawnReviewGatesWithoutGate` through `RemediationDue(StuckReasonAbandonedReview)` instead of calling `spawnReviewGate` directly
4. `end_reason` recording: on circuit-breaker trip, write a structured `end_reason` (e.g. `"parse_error_circuit_tripped"`) so item 6728546b's end_reason observability captures it
5. Escalation: after consecutive triage parse_error cap (configurable, default 3 per SWE-agent max_requeries pattern), notify owner via existing notification bus with NOTIFICATION_TYPE_ERROR
6. All thresholds configurable via `config.json` / `AppConfig`

**Out of scope:**
- Changes to the shared `RemediationBackoffSchedule` (used by all StuckReason types)
- UI for viewing circuit-breaker state (covered by backlog-stuck-item-visibility)
- Cross-host circuit breaker state (in-memory per-process is sufficient)

## Acceptance Criteria

1. After 3 consecutive `parse_error` triage failures for the same item, the item is marked stuck (`StuckReasonOrphanedTriage`) immediately without waiting for the periodic detection sweep; subsequent auto-triggers are gated by `RemediationDue`.
2. After 3 consecutive `pool_saturated` triage failures, an in-memory hold prevents re-trigger for at least 30 minutes; after the third consecutive `pool_saturated` within a window, `MarkStuck` creates a durable `StuckReasonOrphanedTriage` row.
3. The consecutive failure thresholds for `parse_error` and `pool_saturated` are configurable via `AppConfig` (not hardcoded); defaults are 3.
4. The dequeue spawn path applies an in-memory hold on the failing item synchronously before `MarkStuck`/`RemediationDue` completes, so no second claim can proceed for the same item within that guard's tick.
5. `respawnReviewGatesWithoutGate` checks `RemediationDue(StuckReasonAbandonedReview)` before spawning a review gate for any item whose prior review session ended in failure; items currently gated are skipped (not errored).
6. When the triage circuit breaker trips (parse_error consecutive cap reached), the owner receives an escalation notification (`NOTIFICATION_TYPE_ERROR`, urgent=true, important=true) with the item title and reason.
7. When the dequeue spawn circuit breaker escalates to permanent park (unchanged from existing path), the owner receives the existing "Backlog spawn keeps failing" notification unchanged.
8. All new thresholds and hold durations are exercised in unit tests; the existing `dequeueSpawnGuard` behavior is not regressed.
9. A new flow-analytics `end_reason` value `"triage_circuit_tripped"` is emitted when the triage circuit breaker gates a re-trigger; it appears in `itemlink.FailureEndReasons`.
10. `make ci` passes with no new lint/test failures.
