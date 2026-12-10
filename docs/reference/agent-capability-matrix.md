# Agent Capability Matrix (triage, review, diagnose, work)

What each backlog pipeline role is actually granted, traced to the code that sets it.
Line numbers are as of the commit that added this page; the symbol names are the stable anchor.

## Matrix

| Capability | triage | review (headless, diff present) | review (headless, empty diff: codebase-read) | review (gate session) | diagnose | work |
|---|---|---|---|---|---|---|
| Runner | headless `claude -p` | headless `claude -p` | headless `claude -p` | tmux Claude session | tmux Claude session | tmux Claude session |
| WorkDir | item worktree, else `item.RepoPath` | none | resolved worktree, else repo (`resolveCodebaseWorkDir`) | work session's worktree, else `item.RepoPath` | `item.RepoPath` | item worktree |
| AllowedTools | none | none | `Read,Grep,Glob` | none (unrestricted) | `DiagnosticSessionAllowedTools` | none (unrestricted) |
| PermissionMode | none (CLI default) | none | `bypassPermissions` | `auto` | `auto` | `auto` |
| MCP tools | whatever the CLI config loads | same | same | stapler-squad MCP | stapler-squad MCP, gated server-side | stapler-squad MCP |
| Run tests / git / gh | WorkDir-bearing call can run Bash under the CLI's default mode | no tools | no Bash: `Read,Grep,Glob` only | yes (Claude Code Bash) | yes (`Bash` listed) | yes |
| Sees the diff | no (writes plan artifacts) | inline in prompt (`getWorkSessionDiffTruncated`, may be truncated) | no diff; reads the tree with tools | prompt preamble gives `git diff <base>..<branch>` | n/a | n/a |
| Missing-capability behavior | `parse_error` / `pool_saturated` end_reasons | n/a (no capability needed) | **spawn refused**: `capability_self_check_failed`, `codebase_dir_missing` | falls back to `item.RepoPath` (always exists) | spawn error | spawn error |

## Where each grant is set

- **Triage call options** — `triageCallOptions` (`server/services/backlogsvc/triage/trigger_triage.go:987`) sets `WorkDir`, model, cost and turn caps only; no `AllowedTools`, no `PermissionMode`. The call site (`trigger_triage.go:575-588`) documents why `bypassPermissions` is deliberately not added.
- **Review call options** — `BuildReviewCallOptions` (`session/backlog/pipeline/review.go:428`): empty diff gets `WorkDir=codebaseWorkDir`, `AllowedTools=headless.CodebaseReadAllowedTools` (`session/headless/features.go:210`, `Read,Grep,Glob`), `PermissionMode=bypassPermissions`, timeout `CodebaseReadCallTimeout` (`features.go:191`); a real diff gets zero-value `CallOptions{}`.
- **Review gate session** — `SpawnReviewSession` (`server/services/sessioncreate/spawn.go:96`) goes through `CreateDirectorySession` (`spawn.go:169`): `PermissionModeAuto`, one-shot, hidden, no `AllowedTools`. The target directory comes from `reviewTargetFor` / `resolveReviewTarget` (`spawn.go:74`), falling back to the repo path.
- **Diagnose session** — `SpawnDiagnosticSession` (`spawn.go:147`) passes `AllowedTools: DiagnosticSessionAllowedTools` (`spawn.go:129`).
- **Work session** — created in `backlog_service_triage.go` via `CreateWorktreeSession` / `CreateDirectorySession` (`server/services/backlogsvc/backlog_service_triage.go:988-990`), `PermissionModeAuto`, not one-shot, not hidden.

## `AllowedTools` is not a security boundary

Under `--permission-mode bypassPermissions` the CLI does not enforce `--allowedTools` for Bash
(ADR-001, 2026-07-15 addendum; see the doc comments at `review.go:432` and `spawn.go:119`).
The real enforcement for diagnose is server-side (`server/mcp/diagnose_role_gate.go`,
`denyIfDiagnoseCaller`). Treat the `AllowedTools` column as intent and defense-in-depth.

## Required-capability checks for review

`TriggerReReview` (`server/services/backlogsvc/triage/headless_run.go`) refuses to spawn a
codebase-read review when a required capability is missing. It records a review `ItemSession`
ended with a named `end_reason`, records **no verdict**, notifies the operator, and returns
`FailedPrecondition` wrapping `triage.ErrReviewCapabilityMissing`:

| end_reason | Condition | Constant |
|---|---|---|
| `codebase_dir_missing` | empty diff and the codebase-read directory is gone from disk | `backlog.ReviewEndReasonCodebaseDirMissing` |
| `capability_self_check_failed` | `headless.DefaultCapabilitySelfCheck` could not read a probe file with WorkDir+AllowedTools+PermissionMode | `backlog.ReviewEndReasonCapabilitySelfCheckFailed` |

A refusal is not an UNVERIFIABLE verdict, so it no longer appears in the verdict summary. Find
refusals with `end_reason` on review `ItemSession` rows. `session/flow/verdict.go` keeps its
old summary prefixes so historical verdicts still classify.

Other `end_reason` values on headless sessions come from `classifyHeadlessCallError`
(`headless_run.go`): `pool_saturated`, `idle`, `timeout`, `shutdown`, `claude_not_found`,
`subprocess_start_error`, `fanout_ceiling`, `cost_ceiling`, `other`.

## Known gaps (not fixed here)

- Triage `parse_error` and `pool_saturated` outcomes have `end_reason` but no counter metric.
- Diff truncation for the headless diff path is tracked separately (PR #1546); self-check
  flakiness is tracked in item 27bc329f.
