# Validation Plan: agent-capability-audit

## AC-0: Capability matrix document
- **Test**: Read `docs/reference/agent-capability-matrix.md`; each table cell has a cited file path.
- **Edge case**: AllowedTools row notes "no real enforcement" per ADR-001; matrix is not misleading.
- **Security criterion check**: Document must NOT claim AllowedTools is a security boundary.

## AC-1: Dir-missing guard pre-call
- **Test**: Unit test in `headless_run_test.go` or `review_gate_test.go` — when `codebaseWorkDir`
  does not exist and `diff == ""`, verify `RecordDegradedReviewVerdict` is called with the
  `"codebase-read-dir-missing"` path label before any headless call.
- **Edge case**: `diff != ""` (normal review path) must NOT be affected by the dir check.
- **Edge case**: `codebaseWorkDir` exists but is empty — should proceed normally to capability check.

## AC-2: parse_error / pool_saturated counters
- **Test**: Unit test verifying that `classifyHeadlessCallError(headless.ErrPoolSaturated, ...)` returns
  `"pool_saturated"` and that the counter with `{reason="pool_saturated"}` is incremented.
- **Test**: Unit test verifying parse failure logs the capture file path.
- **Edge case**: `captureHeadlessFailure` returns `""` (write failure) — log must still fire for the
  parse error itself, capture-path log line must be skipped (no empty path logged).

## AC-3: Capability self-check integration test
- Existing: `TestPool_RealClaude_WorkDirWithToolFlags_GrantsReadAccess` already covers happy path.
- **New test**: Table-driven test in `capability_check_test.go` covering:
  - success cached → Ensure returns true without re-running probe
  - failure within 20m window → Ensure returns false without re-running probe
  - failure outside 20m window → Ensure re-runs the probe
  - missing-dir degraded path → `RecordDegradedReviewVerdict` called, no Ensure call

## AC-4: Every UNVERIFIABLE has a machine-readable path label
- **Test**: Grep `server/services/backlogsvc/triage/headless_run.go` for every
  `RecordDegradedReviewVerdict` call — each must supply a non-empty `path` argument that is
  not the generic `domain.ReviewVerdictUnverifiable` constant string.
- **Review**: Code review confirms no new `RecordDegradedReviewVerdict` or `UNVERIFIABLE` verdict
  recording without a labeled path.

## Edge cases and error scenarios
- Worktree cleaned up between work session exit and review trigger (the original motivation for this item).
- Pool saturated at high load: `ErrPoolSaturated` is returned immediately with no actual subprocess
  — the counter must increment, not fall through to `other`.
- Capability check flaps: probe succeeds, then 25 minutes later a fresh review arrives —
  success cache is process-lifetime, so the new check skips the probe and trusts the cache.
  No re-probe needed. Documented in matrix.
