# Requirements: review-queue-extract-hooks

**Date**: 2026-12-24
**Type**: refactor
**Complexity**: 2 — localized multi-file refactor with zero functional change and strict flag-off identity

## Problem Statement

`ReviewQueuePanel.tsx` grew from 1961 to 2130 lines (+169 net) during the review-queue-revamp feature work. ADR-041 budgeted <= 30 lines of growth; the actual growth was +162 net (measured with `git diff --shortstat aeb647e51^ origin/main`). The overage came from 15 inline `dense` / `density === "dense"` branches embedded directly in the panel instead of being extracted while the flag was still unproven. Those branches are now proven (flag defaulting on is the next owner step), so extraction is unblocked.

The file is well past the `revive file-length-limit` CI gate (1000 lines for a single file) at 2130 lines. This violates ADR-041 decision 1 and makes the panel hard to navigate and test independently.

## Goals

1. Bring `ReviewQueuePanel.tsx` back toward its pre-revamp size (~1961 lines reduced to ~1800 or below), following ADR-041 extraction plan.
2. Extract three cohesive slices from the panel:
   - **`DenseQueueBody`** (`queue/DenseQueueBody.tsx`) — the dense list, tray and live-region.
   - **`useQueueFilters`** (`queue/useQueueFilters.ts`) — all filter state (12 filter sets + URL keys), clearAllFilters, active-filter count, available option lists, and filter handlers.
   - **`useQueueDecisions`** (`queue/useQueueDecisions.ts`) — decision runner, skip/undo, locallyResolved bookkeeping, runDecision helper, skipDenseRow, and elsewhere-watcher.
3. Zero behavioral change: flag-off (legacy) output must remain byte-identical with the pre-refactor output.
4. No new feature flags or API surface added.

## Users / Consumers

- Developers editing or reviewing `ReviewQueuePanel.tsx` and its dense-layout behavior.
- CI/CD (lint gate: `revive file-length-limit`, jscpd duplication gate, complexity gate).
- Existing tests (`ReviewQueuePanel.test.tsx`, `ReviewQueuePanel.dense.test.tsx`) — must still pass unmodified.

## Success Metrics

- `ReviewQueuePanel.tsx` shrinks to no more than 1850 lines (from 2130).
- `bun run lint:duplicates` passes (jscpd threshold 0.14%).
- `make quick-check` passes (build + test + lint).
- The identity test `renders the same DOM for density=legacy as for the default (flag off)` continues to pass.
- No existing test modified.

## Constraints

- No source code change to any file outside the extraction targets except the panel itself and new files in `queue/`.
- Flag-off byte-identity must hold.
- Vanilla-extract CSS classes stay in `ReviewQueuePanel.css.ts`; the new components import from there.
- Extracted hooks live under `web-app/src/components/sessions/queue/`.
- No new feature flags.
- jscpd `minLines: 20 / minTokens: 200` gate must not regress.

## Non-Goals (Out of Scope)

- Extracting the legacy (non-dense) `renderQueueItem` / `renderItemActions` body.
- Moving CSS to vanilla-extract files for the new components.
- Adding new functionality to the extracted pieces.
- Changing the `ReviewQueuePanelProps` interface.

## Acceptance Criteria

1. `ReviewQueuePanel.tsx` is no more than 1850 lines after the extraction.
2. A new `queue/DenseQueueBody.tsx` exists and renders the dense list, tray, live region, and undo snackbar when `density="dense"`.
3. A new `queue/useQueueFilters.ts` exports `useQueueFilters` returning all filter sets, handlers, active count, available option lists, and `clearAllFilters`.
4. A new `queue/useQueueDecisions.ts` exports `useQueueDecisions` returning `decisions`, `skipUndo`, `locallyResolved`, `runDecision`, `skipDenseRow`, and the `elsewhere` state.
5. `ReviewQueuePanel.tsx` calls the three extracted units and passes their return values down.
6. `bun run lint:duplicates` passes (no jscpd regression).
7. `make quick-check` passes (no CI regression).
8. The existing dense identity test `renders the same DOM for density=legacy as for the default (flag off)` passes without modification.
9. All existing `ReviewQueuePanel.test.tsx` and `ReviewQueuePanel.dense.test.tsx` tests pass without modification.
10. New unit tests for `useQueueFilters` and `useQueueDecisions` cover happy path, URL-round-trip for filters, and the `runDecision` / `skipDenseRow` paths.
