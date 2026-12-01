# Requirements: diff-budget-size-gate

## Problem Statement

Review quality collapses on large diffs: 23 of 52 UNVERIFIABLE verdicts in the 30 days to 2026-11-10 were truncated diffs. PR #1546 improved how truncation is chosen (file-aware ranking, partial-file cuts, leftover-budget redistribution) but truncation still happens. The root cause is upstream: items enter triage without any scope estimate, so the reviewer later receives a diff that simply cannot fit the review context.

External evidence supports the direction: METR research shows success rates fall with task length; Anthropic's internal harness found one-feature-per-session fixed context exhaustion.

## Goal

Gate items at triage intake. When an item's scope exceeds a configurable budget (default: ~300 changed lines, ~8 files, one subsystem), auto-split it into scoped sibling items rather than letting the reviewer see a truncated slice. Budget thresholds are config-tunable from real verdict data.

## Scope

- **In scope:** Item size estimation at triage trigger time; threshold comparison against config; auto-split of oversized items into sibling items; config keys for budget limits; metrics/logging for split events; unit tests
- **Out of scope:** Changing the existing `TruncateDiffByFile` behavior; changing the review prompt builder; UI changes beyond surfacing the split in the existing backlog list

## Acceptance Criteria

1. When `TriggerTriage` is called on an item whose estimated scope exceeds the configured line and file count thresholds, the item is split into N sibling items (N = ceil(scope/budget)), each with a scoped title/description, before any headless session is started.
2. Split produces sibling items using `Storage.CreateBacklogItem`; the original item transitions to a "split" terminal state (or stays as a placeholder parent) with a human-readable explanation referencing the siblings by ID.
3. Scope estimation works without a live git diff when only text fields are available (description + AC line count as the proxy), and uses a real git diff (via `git.FileStatsBetween` on the item's PR ref/base branch) when branch/PR info is present.
4. The budget thresholds (`TriageSplitMaxLines`, `TriageSplitMaxFiles`) are readable from `config.Config` with documented defaults (300 lines, 8 files), are validated on load (must be > 0), and can be changed without restart via the existing config reload path.
5. Each split sibling inherits the original item's `RepoPath`, `BaseBranch`, `Category`, `Priority`, and `AutoSpawnSession`/`AutoCreatePR`/`AutoApprovePlan` flags; the sibling's title is scoped (e.g., "Original title [part 1/N: <subsystem>]") and description retains the full original context plus a "covers files: ..." note.
6. A triage respawn triggered by `TriageRespawner.AutoRespawnTriage` does NOT re-split an already-split item (idempotency guard).
7. The split path emits a structured log line and an operator notification naming the original item, the sibling count, and the estimated scope, mirroring `notifyReworkCapHit`'s pattern.
8. Unit tests cover: (a) below-threshold → no split, (b) exactly-at-threshold → no split, (c) above-threshold → correct sibling count, (d) sibling field inheritance, (e) idempotency guard prevents re-split, (f) config validation rejects zero/negative thresholds.
9. `make quick-check` passes (build + tests + lint) with no new lint findings.

## Non-Goals

- Automatic merging of sibling PRs into an integration PR (epic model already handles that path separately)
- UI for manually triggering a split
- Changing truncation behavior in `TruncateDiffByFile`
