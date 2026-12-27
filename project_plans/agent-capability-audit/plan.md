# Implementation Plan: agent-capability-audit

## Executive Summary

Pipeline-role capability gaps are smaller than the item description suggests: most machinery
(dir-missing guard, path labels, error classification, capture files) already exists in
`TriggerReReview`. Two real gaps remain: `parse_error`/`pool_saturated` outcomes lack queryable
counters, and no single reference document covers all four roles. Work is primarily a documentation
task (capability matrix) plus targeted observability improvements.

## Implementation Approach

### Phase 1 — Capability matrix document (docs, S)
Write `docs/reference/agent-capability-matrix.md` covering triage, review (both paths), diagnose,
and work roles. Each row in the matrix cites the exact file+line where the value is set. Include a
"Known non-enforcement" note for AllowedTools citing ADR-001's 2026-07-15 addendum.

### Phase 2 — Dir-missing guard verification (backend, S, confirmed no-op)
Verified: `ReviewGateRunner.Run` spawns a tmux-backed Claude session, not a headless call.
When the worktree is gone, `resolveReviewTarget` falls back to `item.RepoPath`. The dir-missing
guard in `headless_run.go:340-347` only applies to `TriggerReReview` and is already present.
Document this in the capability matrix; no code change needed.

### Phase 3 — parse_error capture-path observability (backend, S)
In `trigger_triage.go` near line 665, log the `captureHeadlessFailure` return value (the file path)
at WARN level alongside the existing parse-error log. Pattern:
```go
capturePath := h.captureHeadlessFailure(isID, raw)
if capturePath != "" {
    log.Warn("[TriggerTriage] parse failure captured to disk", "capturePath", capturePath, "item", item.ID)
}
```

### Phase 4 — Headless outcome counters (backend, M)
Add a `headless_session_ended_total{role, reason}` Prometheus counter using the existing
`classifyHeadlessCallError` output for review, and the existing `end_reason` write for triage.
Label values: bounded set from `classifyHeadlessCallError` + `parse_error` + `pool_saturated`.

### Phase 5 — Tests (test, S)
1. Test the `ReviewGateRunner` dir-missing guard if added in Phase 2 (table-driven, existing pattern).
2. Test that `parse_error` sessions log a non-empty capture path (verify log output or capture function call).

## Task Breakdown

| # | Task | Estimate | Category |
|---|---|---|---|
| 1 | Write `docs/reference/agent-capability-matrix.md` with file+line citations | S (2h) | docs |
| 2 | Log parse_error capture file path in `trigger_triage.go` after `captureHeadlessFailure` | S (0.5h) | backend |
| 3 | Add `headless_session_ended_total{role,reason}` counter to triage and review paths | M (3h) | backend |
| 4 | Tests for parse_error capture-path log | S (1h) | test |
| 5 | Tests for pool_saturated counter increment | S (1h) | test |

## Dependencies and Blockers
- No external blockers.
- Item 27bc329f (self-check improvements) is a dependency only if its changes move the probe
  or change `Ensure`'s interface — unlikely; both items are independent.
- PR #1546 (diff truncation) is independent.

## Cost Estimates
- S task: ~1 LLM turn wave, low cost
- M task: ~2-3 turn waves, medium cost
- Total: ~6-8 LLM turns across the implementation

## Scope Note (PR #2096)

Delivered: Phase 1 (matrix) and a deliberate change to Phases 2 and 5: both headless review refusal paths now fail the spawn (`failReviewSpawn`, FailedPrecondition, named `end_reason`) instead of recording an UNVERIFIABLE verdict, with tests. Not delivered, left as follow-ups: Phase 3 (parse_error capture-path WARN in `trigger_triage.go`) and Phase 4 (`headless_session_ended_total{role,reason}` counter) with their tests.
