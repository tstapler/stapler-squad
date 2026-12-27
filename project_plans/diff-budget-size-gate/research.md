# Research: diff-budget-size-gate

## Existing Infrastructure

### TriggerTriage (server/services/backlogsvc/backlog_service_trigger_triage.go)
- Called from `BacklogService.TriggerTriage` RPC handler
- Validates item is in `idea`/`ready`, confirms `repo_path` is an absolute path
- Tombstones orphaned open sessions (atomic `triageInFlight` guard)
- Calls `s.triagePromptFor(item, artifactAbsPath)` → `BuildHeadlessTriagePrompt`
- Creates an `ItemSession` row, then launches a goroutine via `headlessPool`
- **No diff-budget or scope estimation happens today** — injection point is before the goroutine launch

### Storage.CreateBacklogItem
Used by the epic integration-child creation path. The same call can create sibling items. Required fields: `Title`, `Description`, `RepoPath`, `Status` (→ `idea`). Optional fields: `Priority`, `Category`, `BaseBranch`, `AutoSpawnSession`, `AutoCreatePR`, `AutoApprovePlan`, `AcceptanceCriteria`.

### BacklogItemData fields (session/domain/backlogdto/)
- Text: `Title`, `Description`, `AcceptanceCriteria` (AcCriteriaJSON slice)
- Repo context: `RepoPath`, `BaseBranch`
- Flags: `SkipReviewGate`, `SkipPlanning`, `AutoSpawnSession`, `AutoCreatePR`, `AutoApprovePlan`, `ReworkCapOverride`
- Cost: `CostBudgetThresholdUsd`
- Epic: `IsIntegrationChild`, `IntegrationChildID` — not reusable for general splits
- **Missing:** `SizeEstimate`, `SplitFromItemID`, `IsSplit` — must be added or tracked via description text

### Git diff estimation (session/git/)
`git.FileStatsBetween(repoPath, baseCommit, headCommit)` returns `[]FileStats{Path, Additions, Deletions}`. Can be called without a live session. For items without a PR ref or commits, the proxy is description + AC text length.

### Config system (config/config.go)
`config.Config` is a JSON file read at startup and hot-reloaded. New keys follow the pattern of `HeadlessTriageMaxTurns` / `HeadlessTriageMaxCostUSD`: add a field to the struct, add a validation call in `Validate()`, add a `OrDefault()` accessor. Config is surfaced through `BacklogService`'s constructor dependency (`s.cfg`).

### Review diff budget (session/review_diff_budget.go)
`TruncateDiffByFile(raw, limit)` performs file-aware byte-budget truncation at review time. This feature does NOT change that function — the split gate is upstream, at triage intake.

### Existing notifications pattern
`notifyReworkCapHit` → `s.storage.MarkStuck(...)` + `s.eventBus.Publish(...)`. Same pattern applies for a split notification.

## Key Decisions

### Where to inject the split gate
**Before** the headless session goroutine launch inside `TriggerTriage`. After item validation and orphan cleanup, before `CreateItemSession`. This matches where cost/fanout ceilings are checked.

### How to represent "this item was split"
Two options:
1. **Description annotation only** — append "Split into N siblings: id1, id2, ..." to the original item's description, leave it in `idea` status, let the operator archive it manually.
2. **New `StuckReason`** — `StuckReasonOversizedScope` parking the original item with a human-readable message naming the sibling IDs.

Option 2 reuses the existing `MarkStuck` + `MarkStuckNotified` pattern and surfaces the split in the UI's existing stuck-item panel. Preferred.

### Scope estimation algorithm
Priority order:
1. If item has a known PR number and repo_path, fetch the diff via go-git and count changed lines + files (`git.FileStatsBetween`).
2. Otherwise, use `len(description) + sum(len(ac.Text) for ac in ACs)` as a proxy line count (1 "line" = 80 chars). Files = 0 (no-split if only text proxy is available? No — allow splitting on text proxy too, since huge descriptions are themselves a signal of scope).
3. Configured thresholds: `TriageSplitMaxLines` (default 300), `TriageSplitMaxFiles` (default 8).

### Sibling content generation
Cannot call an LLM during triage intake (adds latency, cost, and a new failure mode). Generate siblings from the original item's ACs: partition ACs into N groups, one sibling per group. Each sibling title is `"<original title> [part k/N]"`. Each sibling description is the original description plus a "Covers ACs: [k]" note. When ACs are absent, split into N=2 siblings with equal description halves (a rough heuristic that works best when the user later edits).

### Idempotency guard
Before splitting, check whether the item already has a `StuckReasonOversizedScope` row. If so, do not re-split. This guard runs in `AutoRespawnTriage` and also at the top of the split path in `TriggerTriage`.

## Risks

- **Too-aggressive splitting** on items that look large but are single-concern (e.g., a large config change). Mitigated by: making thresholds configurable, defaulting conservatively (300 lines is a lot for a single AC), and surfacing the sibling list so operators can archive spurious siblings.
- **AC partition produces unbalanced siblings.** Mitigated by keeping a minimum of 1 AC per sibling and noting the original description in full.
- **go-git diff fetch failure** (network, missing ref). Mitigated by falling back to text-proxy estimation with a warning log.

## External Evidence

- METR (2025-03-19): Success rate on complex tasks falls with task length. Smaller, scoped tasks have higher completion probability.
- Anthropic harness: One-feature-per-session fixed context exhaustion in long-running agents.
- Local data: 23/52 UNVERIFIABLE verdicts from truncated diffs in 30 days. Split gate removes the upstream cause.
