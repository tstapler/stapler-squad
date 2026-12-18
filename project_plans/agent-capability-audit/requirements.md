# Requirements: Agent Capability Audit and Gap Fix

**item_id:** 89a8a6a3-d444-4eda-842e-f6d0919f07df  
**project:** agent-capability-audit

## Background

In the 30 days to 2026-11-19, 17 of 52 UNVERIFIABLE review verdicts came from a codebase-read
capability self-check failure (`CodebaseReadCapabilitySelfCheck.Ensure` returned false before the
real headless call could run). Additionally: 13-23 UNVERIFIABLE were from truncated diffs hiding
the reviewed code, 17 triage sessions ended with `parse_error`, and 7 with `pool_saturated`.
One review died because the `codebaseWorkDir` passed to `BuildReviewCallOptions` did not exist on
disk (the work session's worktree had been cleaned up before review ran).

## Scope

This item is specifically about:
1. **Capability matrix** — document what each pipeline role (triage, review, diagnose, work) is
   actually granted (WorkDir, AllowedTools, PermissionMode, MCP servers, network, git/gh, diff
   access).
2. **Early loud failure** — when a required capability is missing at spawn time, fail the spawn
   loudly (a labeled error outcome, not a silent UNVERIFIABLE verdict).
3. **Missing-WorkDir gap** — when `codebaseWorkDir` resolves to a non-existent directory (worktree
   already cleaned up) for the codebase-read path, detect it before the headless call rather than
   producing an unreadable UNVERIFIABLE verdict.
4. **Capability check improvements** — the self-check's 20-minute failure cache and the fact that
   it blocks all codebase-read reviews in a process may need revision.

This item does NOT duplicate:
- **27bc329f** (self-check failures): that item is specifically about the `WorkDir+AllowedTools+
  PermissionMode` smoke test itself.
- **PR #1546** (diff truncation): truncation and per-file stat with on-demand reads.

## Roles in scope

| Role | Runner | Key capabilities needed |
|---|---|---|
| **triage** | headless LLM subprocess | WorkDir (artifact dir), Read/Grep/Glob, write plan files |
| **review** | headless LLM subprocess | diff-path: no WorkDir; codebase-read-path: WorkDir+AllowedTools+PermissionMode |
| **diagnose** | tmux-backed Claude session | AllowedTools list, MCP stapler-squad tools, Read/Grep/Glob/Bash, repo WorkDir |
| **work** | tmux-backed Claude session | Unrestricted AllowedTools, PermissionMode auto, WorkDir=repo |

## Acceptance Criteria

0. A written capability matrix (`docs/reference/agent-capability-matrix.md`) covers all four roles: triage, review (both paths), diagnose, work.
1. The capability matrix documents that `TriggerReReview` already has a pre-call dir-missing guard (`headless_run.go:340-347`) producing `codebase-read-dir-missing`, and that `ReviewGateRunner.Run` does not need one (it spawns a tmux session, not a headless call).
2. The `parse_error` and `pool_saturated` outcomes for triage are exposed in observable counters/logs with enough context (item ID, session ID, error detail) to diagnose root causes without log-spelunking.
3. The capability self-check (`CodebaseReadCapabilitySelfCheck`) is exercised via a focused integration test that covers the happy-path and the missing-WorkDir degraded path.
4. No new UNVERIFIABLE verdict uses the generic `ReviewVerdictUnverifiable` constant without also recording a machine-readable `path` label that names the degradation reason.
