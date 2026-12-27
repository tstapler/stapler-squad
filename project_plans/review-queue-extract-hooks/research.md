# Research: review-queue-extract-hooks

**Date**: 2026-12-24

## Codebase Findings

### ReviewQueuePanel.tsx: current state

- **File**: `web-app/src/components/sessions/ReviewQueuePanel.tsx`
- **Line count**: 2130 (measured directly).
- **Pre-revamp baseline**: 1961 lines (ADR-041 amendment notes "+162 net, 307 insertions / 145 deletions").
- **Growth overage**: +169 net vs. pre-revamp, +132 net vs. ADR-041's budget (<=30 net).

### Dense-layout inline branches (the extraction targets)

Grep-confirmed locations of `density === "dense"` / `dense` conditional branches inside the panel:

| Lines (approx) | Branch | Extract to |
|---|---|---|
| 697–698 | `const dense = density === "dense"` guard variable | stays as local const |
| 718–720 | `hiddenIds = dense ? skipUndo.hiddenIds : NO_IDS` | `useQueueDecisions` |
| 870–878 | `elsewhere` useEffect (dense-only) | `useQueueDecisions` |
| 885 | `useRovingRows` (dense-only params) | stays in panel (needs `items`) |
| 893 | `enableKeyboardShortcuts: density !== "dense"` | stays (useReviewQueueNavigation call) |
| 1176–1318 | `renderItemActions` (dense `runDecision`/`skipDenseRow` paths) | `useQueueDecisions` returns callbacks |
| 1329–1337 | `renderQueueItem` dense branch returns `ReviewQueueRow` | `DenseQueueBody` |
| 1537–1551 | `QueueLiveRegion` and `QueueUndoSnackbar` (dense-only JSX) | `DenseQueueBody` |
| 1552–1559 | `QueueDenseHeader` (dense chrome) | already delegated; stays |
| 2025–2026 | `QueueListTray` JSX (dense-only) | `DenseQueueBody` |
| Filter state (lines 419–445) | 12 filter useState + URL params | `useQueueFilters` |
| Filter handlers (lines 996–1111) | makeFilterCycleHandler + 8 handlers | `useQueueFilters` |
| Filter counts (lines 1133–1156) | activeFilterCount, activeFilterLabel | `useQueueFilters` |
| Available options (681–683) | availablePrograms/Categories/Tags | `useQueueFilters` |

### Existing queue/ primitives

The `queue/` directory already has:
- `useDecisionRunner.ts` — `useDecisionRunner`, `decisionKey` (already extracted)
- `useSkipUndo.ts` — `useSkipUndo` (already extracted)
- `useQueueWriteGate.ts` — `useQueueWriteGate`
- `queueFeedback.ts` — `consumeResolvedHere`, `WriteGate`
- `reviewRowFields.ts` — `askKey`, `selectRowFields`
- `QueueListTray.tsx` — renders the bottom phone tray
- `QueueLiveRegion.tsx` — ARIA live region
- `QueueUndoSnackbar.tsx` — undo snackbar
- `QueueDenseHeader.tsx` — dense header (already extracted in revamp)
- `ReviewQueueRow.tsx` — single dense row (already extracted in revamp)

The panel only imports these primitives and assembles them. The extraction task is to push the assembly logic for dense-only paths out of the panel.

### Interface analysis: what `useQueueFilters` must return

```ts
// All consumed by the panel's JSX (filter sheet and renderQueueItem filter logic)
interface UseQueueFiltersResult {
  // filter sets
  priorityFilter: Set<Priority>;
  priorityExcludeFilter: Set<Priority>;
  reasonFilter: Set<AttentionReason>;
  reasonExcludeFilter: Set<AttentionReason>;
  severityFilter: Set<string>;
  severityExcludeFilter: Set<string>;
  programFilter: Set<string>;
  programExcludeFilter: Set<string>;
  categoryFilter: Set<string>;
  categoryExcludeFilter: Set<string>;
  tagFilter: Set<string>;
  tagExcludeFilter: Set<string>;
  prFilter: "all" | "has-pr" | "no-pr";
  divergedOnly: boolean;
  searchText: string;
  sortField: SortField;
  sortDirection: "asc" | "desc";
  groupingStrategy: GroupingStrategy;
  // derived
  activeFilterCount: number;
  hasActiveFilter: boolean;
  availablePrograms: [string, number][];
  availableCategories: [string, number][];
  availableTags: [string, number][];
  bySeverity: Map<string, number>;
  // handlers
  handleFilterByPriority: (v: Priority) => void;
  handleFilterByReason: (v: AttentionReason) => void;
  handleFilterBySeverity: (v: string) => void;
  handleFilterByProgram: (v: string) => void;
  handleFilterByCategory: (v: string) => void;
  handleFilterByTag: (v: string) => void;
  handlePrFilterChange: (v: "all" | "has-pr" | "no-pr") => void;
  handleDivergedOnlyChange: (v: boolean) => void;
  handleSearchTextChange: (v: string) => void;
  handleSortFieldChange: (v: SortField) => void;
  handleSortDirectionChange: (v: "asc" | "desc") => void;
  handleGroupingStrategyChange: (v: GroupingStrategy) => void;
  clearAllFilters: () => void;
}
```

The hook takes `allItems: ReviewItem[]` and `urlFilters`/`setUrlFilter`/`clearUrlFilters` from `useFilterState` (or takes the full `useFilterState` return internally).

### Interface analysis: what `useQueueDecisions` must return

```ts
interface UseQueueDecisionsResult {
  decisions: ReturnType<typeof useDecisionRunner>;
  skipUndo: ReturnType<typeof useSkipUndo>;
  locallyResolved: React.RefObject<Set<string>>;
  runDecision: (sessionId: string, approvalId: string, op: () => Promise<void>) => void;
  skipDenseRow: (queueItem: ReviewItem) => void;
  elsewhere: SkipNotice | null;
  setElsewhere: (n: SkipNotice | null) => void;
}
```

Dependencies: `acknowledgeSession`, `onAcknowledged`, `onSkipSession` props; `approveRequest`/`denyRequest` from ApprovalsContext; `items` for index lookup; `density` guard.

### Interface analysis: what `DenseQueueBody` must receive

```tsx
interface DenseQueueBodyProps {
  items: ReviewItem[];
  currentIndex: number;
  roving: ReturnType<typeof useRovingRows>;
  inlineActions: boolean;
  renderQueueItem: (item: ReviewItem, index: number) => React.ReactNode;
  skipUndo: ReturnType<typeof useSkipUndo>;
  elsewhere: SkipNotice | null;
  setElsewhere: (n: SkipNotice | null) => void;
  writeGate: WriteGate;
  decisions: ReturnType<typeof useDecisionRunner>;
  onSkipDenseRow: (item: ReviewItem) => void;
  onDecide: (item: ReviewItem, approvalId: string, verdict: "approve" | "deny") => void;
  onOpen: (id: string) => void;
  autoResolvedRule: (id: string) => string | undefined;
  needsDecisionItems: ReviewItem[];
  informationalItems: ReviewItem[];
  groupedNeedsDecisionItems: ReturnType<typeof groupTierItems>;
  groupedInformationalItems: ReturnType<typeof groupTierItems>;
  indexById: Map<string, number>;
}
```

### Line-count projection

After extraction:
- Removed from panel: ~350 lines (filter state/handlers/counts: ~220, decisions/skip: ~80, dense JSX assembly: ~50)
- Added to panel: ~15 lines (3 hook calls + destructuring + prop-passing)
- Net panel: ~2130 - 350 + 15 = ~1795 lines (below 1850 target)

New files:
- `useQueueFilters.ts`: ~230 lines
- `useQueueDecisions.ts`: ~90 lines
- `DenseQueueBody.tsx`: ~80 lines
- Tests: ~200 lines each for the two hooks

### jscpd risk

The extracted hooks will not introduce duplication at the 20-line / 200-token level — the filter-handler pattern uses a single `makeFilterCycleHandler` factory already, and the decision/skip pattern is a thin wrapper. No jscpd risk expected.

### CI gates touched

| Gate | Impact |
|---|---|
| `revive file-length-limit` (1000 lines) | Panel still exceeds after extraction (~1795 lines) but new files are below 300 |
| `gocognit/gocyclo` | Frontend only — not applicable |
| `jscpd` (0.14% threshold) | No new duplication expected |
| `make quick-check` (build + test + lint) | Must pass |
| Dense identity test | Covered by existing `ReviewQueuePanel.dense.test.tsx:66` |

Note: the `revive file-length-limit` gate fires at 1000 lines, so the panel at ~1795 still exceeds it. This is a pre-existing condition; the goal is to shrink it, not necessarily below 1000 in a single PR. The gate fires on the last line of the file per the CLAUDE.md note, and the existing panel already exceeds it today — this refactor doesn't worsen it.

### Related files and cross-references

- `web-app/src/components/sessions/__tests__/ReviewQueuePanel.test.tsx` — main panel tests (must pass unchanged)
- `web-app/src/components/sessions/__tests__/ReviewQueuePanel.dense.test.tsx` — dense identity tests (must pass unchanged)
- `web-app/src/lib/hooks/useFilterState.ts` — URL filter persistence hook consumed by the panel (will be consumed by `useQueueFilters`)
- `project_plans/review-queue-revamp/decisions/ADR-041-queue-mode-compact-header-and-row-seam.md` — the original ADR mandating this extraction

## Summary

The extraction is a pure refactor: move ~350 lines of cohesive code from the panel into three new files in `queue/`, then import and call them. No behavioral change, no API change, no flag change. The flag-off identity test already covers the guard. The main risk is prop-threading complexity for `DenseQueueBody` given how many values `renderQueueItem`/`renderItemActions` use; a render-prop or callback pattern keeps that boundary clean.
