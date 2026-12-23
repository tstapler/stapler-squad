# Research: circuit-breaker-spawn-triage

**Date**: 2026-12-01

## Existing Infrastructure

### Dequeue Spawn Backoff (PR #1516)

`/server/services/backlogsvc/backlog_service_dequeue_backoff.go` (330 lines) is a fully-implemented two-tier circuit breaker for work-session spawns:

**In-memory tier (`dequeueSpawnGuard`):**
- `holds map[string]time.Time` — per-item hold expiry
- `streak map[string]time.Time` — real failures within `dequeueStreakWindow` (1h)
- `alerted bool` — fired once for a systemic outage
- `sysHolds map[string]sysHoldEntry` — per-item systemic excusal count + last time
- `refusals map[string]int` — consecutive refusal count per item

**Key constants:**
- `dequeueRefusalHold = 10 * time.Minute`
- `dequeueSystemicHold = 30 * time.Minute`
- `dequeueSystemicItems = 3`
- `dequeueStreakWindow = 1 * time.Hour`
- `dequeueSystemicMaxHolds = 2`
- `dequeueRefusalEscalateAfter = 6`

**Durable tier:** Uses shared `RemediationDue` / `MarkStuck(StuckReasonSpawnFailed)` with `RemediationBackoffSchedule` (30m → 2h → 8h → 24h → 72h → 2×7d cold retries).

**Identified gap:** `recordDequeueSpawnFailure` calls `chargeDequeueSpawnFailure` which does `MarkStuck` → `RemediationDue`. Between the failure event and the completion of this write, the in-memory hold is not set yet. `dequeueSpawnGuard.holdItem` must be called synchronously before `chargeDequeueSpawnFailure` to close this window.

### Triage Spawn Path

`/server/services/backlogsvc/backlog_service_trigger_triage.go`:
- `TriggerTriage` calls headless pool, classifies errors, writes `end_reason` to ItemSession
- `parse_error` written at line 721 — item remains at `idea`, no `MarkStuck` call
- `pool_saturated` written via `endItemSessionForCallError` in `backlog_service_headless_run.go`

`/session/backlog/backlog_lifecycle_triage.go`:
- `reconcileOrphanedTriageItems` (line 241) — periodic sweep detects ended sessions + idea item → `MarkStuck(StuckReasonOrphanedTriage)`
- `reconcileOrphanedTriageRemediation` (line 428) — periodic sweep over open `StuckReasonOrphanedTriage` rows
- `retryOrphanedTriageWithBackoffGate` (line 463) — calls `RemediationDue` before `AutoRespawnTriage`
- `parkBurstTracker` (line 126) — existing park burst tracking
- `recordTriageParkAndMaybeEscalate` (line 159) — fires "Auto-triage paused" notification

**Gap:** After `parse_error`/`pool_saturated`, item sits at `idea` with NO `StuckReasonOrphanedTriage` row until the periodic sweep fires. Any call to `MaybeTriggerTriage`, `AutoRespawnTriage`, or manual triage during this window is ungated.

**New pattern needed:** An in-process `triageFailureGuard` (similar to `dequeueSpawnGuard`) that:
1. Counts consecutive `parse_error` per item; on cap (3), immediately calls `MarkStuck(StuckReasonOrphanedTriage)` and blocks via the durable ladder
2. Applies an in-memory hold on `pool_saturated`; on `holdCount ≥ 3`, calls `MarkStuck`

### Review Gate Respawn Path

`/session/backlog/backlog_lifecycle.go`:
- `respawnReviewGatesWithoutGate` (line 1346) — reconcile-loop-inline spawn of review gates for review-status items without an active gate
- Calls `spawnReviewGate` directly — only `reviewSem` and `ReviewSpawnGuard` (in-flight dedup) prevent fan-out
- No per-item backoff on failure

`/session/backlog/backlog_lifecycle_review.go`:
- `markAbandonedReview` (line 626) — does call `RemediationDue(StuckReasonAbandonedReview)` for abandoned sessions
- `autoReopenWithBackoffGate` (line 192) — uses `RemediationDue(StuckReasonBouncing)` for bounce gate

**Gap:** `respawnReviewGatesWithoutGate` doesn't check `RemediationBlocked(StuckReasonAbandonedReview)` before calling `spawnReviewGate`. An item whose review session failed repeatedly still gets a new gate spawned on each reconcile tick.

### Shared Remediation Gate

`/session/backlog_remediation.go`:
- `RemediationDue(ctx, itemID, reason)` — checks/creates/advances BacklogStuckState row
- `RemediationBlocked(ctx, itemID, reason)` — fast check without advancement
- `MarkStuck` — creates or updates a row; idempotent

`/session/domain/backlog_limits.go`:
- `RemediationBackoffSchedule = []time.Duration{30m, 2h, 8h, 24h, 72h}`
- `MaxRemediationAttempts = 5`
- `MaxRemediationColdRetries = 2`
- `RemediationColdRetryInterval = 7 * 24h`

### End Reason / Flow Analytics

`/session/itemlink/background_outcome.go` line 22:
- `FailureEndReasons` allowlist gates `BackgroundOutcomeFailed` computation
- New `end_reason` values must be added here to be observable

`/server/mcp/tools_backlog_flow_fixture_test.go` line 60:
- `thrash:dequeue_spawn_failed` is a flow analytics construct for `ready<>in_progress` thrash episodes

### Config

`/config/` package — `AppConfig` struct. Retry/backoff thresholds are currently constants in `backlog_service_dequeue_backoff.go` and `backlog_limits.go`. To make thresholds configurable, we add optional fields to `AppConfig.Backlog` (a subfield struct if one exists, otherwise create `BacklogConfig`).

## SWE-Agent max_requeries Pattern

Per https://swe-agent.com/latest/reference/agent/ (search snippet): SWE-agent uses `max_requeries` to cap consecutive parse failures before giving up and escalating. The pattern is:
- Track consecutive same-type failures per item in memory (not global)
- On cap: stop auto-retry, record failure, surface to operator
- Reset counter on any success

This aligns with the proposed `triageFailureGuard` design.

## Adversarial Findings

1. **The dequeue guard already handles most cases.** The 753 `thrash:dequeue_spawn_failed` events may be historical (pre-guard) or represent the restart-after-restart window. The fix here is surgical: add a synchronous pre-write hold.

2. **Triage `parse_error` ≠ transient failure.** A parse failure likely means the AI returned malformed JSON, not an infrastructure issue. Aggressive backoff may not help; the right response is `MarkStuck` immediately and require human intervention (or a prompt fix) rather than N automated retries. Consider treating parse_error after 1 consecutive failure as requiring immediate MarkStuck (not 3).

3. **`pool_saturated` IS transient.** The headless pool is at capacity; a short hold (30m) is correct. Durable ladder should only engage if `pool_saturated` is chronic (e.g., 3 within 2h), suggesting a systemic capacity problem.

4. **Review gate guard must not break the happy path.** Most review gate respawns are for items whose prior review succeeded and the new one legitimately needs to spawn. The `RemediationBlocked` check must only gate items with an OPEN `StuckReasonAbandonedReview` row, not all review-status items.

5. **Config fields must have sensible defaults** so existing behavior doesn't regress if `config.json` is not updated.
