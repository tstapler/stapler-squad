# Existing Features and Patterns

## Already implemented (pre-existing, do not duplicate)

### codebase-read-dir-missing guard (headless_run.go:340-347)
`resolveCodebaseWorkDir` returns a `bool` exists flag; when `workSessionDiff == ""` AND
`!codebaseWorkDirExists`, a labeled UNVERIFIABLE verdict `"codebase-read-dir-missing"` is
recorded before any headless call runs. This guard EXISTS in the codebase already.
**Gap: the dir-missing check is only in `TriggerReReview`, not in `ReviewGateRunner`.**

### classifyHeadlessCallError (`headless_run.go:95-116`)
Buckets every headless call error into one of: `pool_saturated`, `idle`, `fanout_ceiling`,
`cost_ceiling`, `timeout`, `shutdown`, `claude_not_found`, `subprocess_start_error`, `other`.
Result written to `item_session.end_reason`. This EXISTS and is complete.

### captureHeadlessFailure (`headless_run.go:158+`)
Writes the raw LLM output to disk on parse failure. EXISTS. The issue is discoverability, not
the capture itself.

### DegradeIfUnverified (`session/backlog/pipeline/review.go`)
Post-call check: verifies `tool_reads` paths exist; if none match, degrades the verdict.
EXISTS and already adds path label.

### UNVERIFIABLE summary text
Both `TriggerReReview` and `ReviewGateRunner` include the reason in the verdict summary.
Human-readable. EXISTS.

### DiagnosticSessionAllowedTools (`server/services/sessioncreate/spawn.go:129-138`)
Restricts diagnose sessions to a specific tool list. EXISTS. Comment notes it's defense-in-depth
only (AllowedTools has no real enforcement); actual gate is server-side MCP role gate.

## Patterns to reuse

### Path label pattern
`reviewPath` is a string label that flows through the entire review call and ends up logged and
persisted. New degraded reasons follow the same pattern — add a new string label constant in
`pipeline/` or `headless_run.go`, not an integer/enum.

### RecordDegradedReviewVerdict (`session/backlog/pipeline/review.go`)
Used by both dir-missing and capability-check-fail paths. Reuse for any new pre-call degradation.

### endItemSessionForCallError pattern
Good model for pre-call failures too: record the reason label before returning.

### ItemSession.end_reason
The right place to record machine-readable failure cause for metrics/queries.
Schema supports arbitrary string values up to `maxErrorDetailRunes` via `error_detail`.

## Related items
- **Item 27bc329f**: covers the capability self-check smoke test itself (the probe subprocess).
  Do NOT touch the probe implementation here; focus on what happens when it fails.
- **PR #1546**: diff truncation and per-file stat. Do NOT duplicate here.
