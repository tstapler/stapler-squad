# Architecture: Agent Capability Audit

## Capability Matrix (factual, as-implemented)

| Capability | triage | review (diff-path) | review (codebase-read) | diagnose | work |
|---|---|---|---|---|---|
| Runner | headless subprocess | headless subprocess | headless subprocess | tmux Claude session | tmux Claude session |
| WorkDir | artifact dir (plan output) | ❌ none | worktree or repo root | repo root | repo root (or worktree) |
| AllowedTools | ❌ none set | ❌ none | `Read,Grep,Glob,...` | `DiagnosticSessionAllowedTools` | ❌ unrestricted |
| PermissionMode | ❌ none | ❌ none | `bypassPermissions` | `auto` | `auto` |
| MCP tools | ❌ none | ❌ none | ❌ none | stapler-squad subset | all MCP |
| git/gh CLI access | WorkDir bears git | ❌ | WorkDir bears git | WorkDir bears git | WorkDir bears git |
| Diff access | ❌ (artifact writes only) | inline in prompt | ❌ (uses codebase tools instead) | ❌ | ❌ |
| CI/PR status | via prompt text | via prompt text | via tools | via MCP | via tools |
| OneShot | ✅ | ✅ | ✅ | ✅ | ❌ |
| Hidden | ✅ | ✅ | ✅ | ✅ | ❌ |
| Write access | artifact dir only | ❌ | None enforced (bypassPermissions) | AllowedTools defense-in-depth | Full |

Notes:
- `AllowedTools` has no real enforcement for Bash under `bypassPermissions` (ADR-001 addendum)
- Server-side MCP role gate (`server/mcp/diagnose_role_gate.go`) is the real enforcement for diagnose
- Triage `WorkDir` = `triageWorkDir` = the item's `PlanArtifactsPath` or a temp dir

## Identified Gaps (not yet fixed)

### Gap 1: ReviewGateRunner.Run — no dir-missing gap (CONFIRMED NOT A GAP)
`ReviewGateRunner.Run` spawns a **tmux-backed Claude session** (not a headless subprocess call).
When the worktree is gone, `resolveReviewTarget` falls back to `item.RepoPath` — the shared
checkout, which always exists. No dir-missing guard is needed in `ReviewGateRunner.Run`.
`TriggerReReview` does the headless codebase-read call and already has the guard at `headless_run.go:340`.

### Gap 2: parse_error observability
`parse_error` sessions in triage are captured to disk but not surfaced in a queryable counter.
The raw output file path is not logged (only the WARN about the parse failure itself is).

### Gap 3: Capability matrix is undocumented
No single reference doc covers all four roles. Engineers debugging a new role gap must
reverse-engineer it from code every time.

### Gap 4: pool_saturated observation
`pool_saturated` is classified and persisted correctly but not counted in any metric/counter.

## Proposed Architecture

### Task A: Write capability matrix doc
`docs/reference/agent-capability-matrix.md` — the table above, with file+line citations for
each cell. Static reference doc, updated when code changes.

### Task B: (No-op) Dir-missing guard already exists in TriggerReReview
`headless_run.go:340-347` has the guard. `ReviewGateRunner.Run` does not need it (tmux-backed
session with `item.RepoPath` fallback). No code change needed; document this in the matrix.

### Task C: Log parse_error capture path  
In `trigger_triage.go`, after `captureHeadlessFailure`, log the returned capture file path at
WARN level alongside the parse error so it's findable from the same log line.
Pattern: `log.Warn("[TriggerTriage] parse failure captured", "capturePath", capturePath, "item", item.ID)`

### Task D: Add pool_saturated / parse_error counters
Existing metric pattern for headless outcomes. Add `headless_triage_session_ended_total{reason=...}`
using the existing `classifyHeadlessCallError` output.

### Task E: Tests for new guard / existing degradation paths
Table-driven test for the dir-missing guard in `ReviewGateRunner` (if added), and for the
parse_error capture-path log. Mirror `headless_run_test.go`'s existing pattern.
