# Plan: diff-budget-size-gate

## Architecture

The split gate is a pure backend feature added to the existing triage trigger path. No new packages are required; the implementation slots into existing patterns.

```
TriggerTriage (backlog_service_trigger_triage.go)
  ↓ [existing] validate item, tombstone orphans
  ↓ [NEW] estimateItemScope(item) → ScopeEstimate{Lines, Files}
  ↓ [NEW] if scope exceeds thresholds AND not already split → splitOversizedItem(item, scope)
      → creates N sibling BacklogItems via Storage.CreateBacklogItem
      → calls Storage.MarkStuck(original, StuckReasonOversizedScope, msg)
      → emits notification + structured log
      → returns (skipping headless session launch for original)
  ↓ [existing] launch headless triage session
```

### New types / functions

**`session/domain/stuck_reason.go`** (or inline in existing constants file)
- `StuckReasonOversizedScope domain.StuckReason = "oversized_scope"` — matches the pattern of `StuckReasonReworkCap`, `StuckReasonAbandonedReview`, etc.

**`server/services/backlogsvc/backlog_item_scope.go`** (new file)
- `type ScopeEstimate struct { Lines int; Files int; Source string }` (Source: "git_diff" | "text_proxy")
- `estimateItemScope(ctx, item, repoClient) ScopeEstimate` — tries go-git diff first, falls back to text proxy
- `exceedsBudget(est ScopeEstimate, cfg *config.Config) bool`

**`server/services/backlogsvc/backlog_item_split.go`** (new file)
- `splitOversizedItem(ctx, item, est ScopeEstimate, cfg *config.Config, storage Storage) ([]string, error)` — returns sibling IDs
- `partitionACs(acs []domain.AcCriterion, n int) [][]domain.AcCriterion` — round-robin partition
- `siblingTitle(original string, k, n int) string`
- `siblingDescription(original string, acs []domain.AcCriterion, k, n int, source string) string`

**`config/config.go`** additions
- `TriageSplitMaxLines int` (default 300) — lines threshold
- `TriageSplitMaxFiles int` (default 8) — file count threshold
- Validation: both must be > 0
- Accessors: `TriageSplitMaxLinesOrDefault() int`, `TriageSplitMaxFilesOrDefault() int`

**`session/domain/` or `session/domain/backlogdto/`**
- No new persisted fields needed — `SplitFromItemID` tracking is deferred. The `StuckReasonOversizedScope` row on the original item serves as the durable split record. The stuck message contains sibling IDs as text.

### Idempotency guard
Inside `TriggerTriage`, before calling `estimateItemScope`, call `storage.GetStuckState(ctx, item.ID, StuckReasonOversizedScope)`. If it exists, log and return early (do not re-split).

### Sibling content generation (no LLM)
N = `ceil(totalLines / maxLines)`, capped at 10 to prevent explosion. Minimum N=2 (only triggered when over threshold).

AC partition: round-robin assignment. If len(ACs) < N, some siblings get zero ACs — their description says "No specific ACs inherited; scope: see original item".

Inherited fields:
- `RepoPath`, `BaseBranch`, `Category`, `Priority` — always
- `AutoSpawnSession`, `AutoCreatePR`, `AutoApprovePlan` — always
- `SkipReviewGate`, `SkipPlanning` — always
- `CostBudgetThresholdUsd` — always
- `ReworkCapOverride` — always
- `Status` → `idea` (fresh start)

NOT inherited: `IsIntegrationChild`, `IntegrationChildID` (epic wiring belongs on original only).

## Implementation Order

1. Config keys + validation + accessors (config/config.go) — no deps, test first
2. `StuckReasonOversizedScope` constant (session/domain/) — no deps
3. `backlog_item_scope.go` — estimateItemScope + exceedsBudget + unit tests
4. `backlog_item_split.go` — splitOversizedItem + partition helpers + unit tests
5. Wire into TriggerTriage: add idempotency guard + call site + notification
6. Integration test: end-to-end via BacklogService with fake storage

## Testing Strategy

All new logic is pure functions with injected dependencies — no real git, no network, no real storage needed in unit tests.

- `TestEstimateItemScope_*`: text proxy path, git-diff path (fake go-git), fallback on git error
- `TestExceedsBudget_*`: below/at/above threshold for lines and files independently
- `TestPartitionACs_*`: N=2, N=3, N > len(ACs), N=1 (no split)
- `TestSplitOversizedItem_*`: sibling count, field inheritance, stuck state written, idempotency
- `TestTriggerTriage_SplitGate_*`: integration test through BacklogService with fake storage asserting no headless session started when split fires

## Adversarial Review

**Concern:** Splitting by AC partition is arbitrary — sibling scope may still be large if the original has only 2 ACs.
**Response:** The scope estimate uses line count, not AC count. When ACs < N, the split defaults to N=2 with text-halving. Operators can edit sibling descriptions before triage runs. The goal is a forcing function for scope reduction, not perfect automatic decomposition.

**Concern:** `StuckReasonOversizedScope` parking the original forever — no auto-archive.
**Response:** Consistent with `StuckReasonReworkCap` (also manual). The notification names the siblings so operators know what to do. Auto-archive of the parent is a future enhancement; the requirement doesn't mandate it.

**Concern:** go-git diff fetch on a branch with no commits yet fails silently.
**Response:** Explicit fallback to text proxy with a `log.Warn` line. `ScopeEstimate.Source = "text_proxy"` surfaced in the notification so operators know which estimate type fired.

**Concern:** N capped at 10 — an item with 3000 changed lines gets 10 siblings of 300 lines each; that's still the threshold per sibling.
**Response:** Correct. Each sibling is at the threshold, not under it. The cap prevents explosion of siblings from pathologically large items. Uncapped: a 100-file monorepo sweep produces 12-13 siblings which is unmanageable.

**Concern:** Depguard / leaf-package rules.
**Response:** New files land in `server/services/backlogsvc/` (the existing hub that owns triage), not a new leaf. No new cross-package imports beyond what `backlog_service_triage.go` already uses. `make gazelle` after adding files.

## Implementation drift (recorded at verify)

- Idempotency: the open `oversized_scope` row is the record (resolved rows do not block, giving operators an escape hatch). The row is written after siblings; a failed or not-applied write rolls the siblings back.
- Siblings carry a `split-from:<id>` label that exempts them from the gate (text proxy would otherwise re-split a full-description copy). A persisted `SplitFromItemID` field remains deferred; a label rewrite by an import sync would re-enable gating.
- Text-halving for items with fewer ACs than siblings is not implemented; such siblings are told to derive their slice from the description.
- Git-diff source is the last completed work session's commit range (no PR head ref exists on items); `fileStatsFunc` is injected into `estimateItemScope` only.
- Config keys live in config.json only; no sessiondefaults/proto plumbing.
