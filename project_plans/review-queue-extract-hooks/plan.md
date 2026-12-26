# Plan: review-queue-extract-hooks

**Date**: 2026-12-24
**Adversarial review**: see validation.md

## Objective

Extract `DenseQueueBody`, `useQueueFilters`, and `useQueueDecisions` from `ReviewQueuePanel.tsx` to bring the panel back toward its pre-revamp size (~1800 lines from ~2130), completing the follow-up deferred in ADR-041.

## Stories

### Story 1: Extract `useQueueFilters`

**Goal**: Pull all filter state, URL-persistence, handlers, available-option lists, and derived counts into `queue/useQueueFilters.ts`.

**Files changed**:
- Create `web-app/src/components/sessions/queue/useQueueFilters.ts`
- Create `web-app/src/components/sessions/queue/__tests__/useQueueFilters.test.ts`
- Edit `web-app/src/components/sessions/ReviewQueuePanel.tsx` (replace 220 lines of state/handler/count with one call + destructure)

**What moves**:
- `FILTER_URL_KEYS` constant (or re-export)
- `DEFAULT_SORT_FIELD`, `SORT_FIELDS`, `SEVERITY_FILTER_VALUES`, `KNOWN_RISK_LEVELS`, `UNRECORDED_SEVERITY`
- All 12 `useState` filter sets and their `urlFilters`-seeded initializers
- `bySeverity` useMemo
- `availablePrograms`, `availableCategories`, `availableTags` useMemo
- `makeFilterCycleHandler` factory + 6 filter-cycle handlers
- `handlePrFilterChange`, `handleDivergedOnlyChange`
- `handleSearchTextChange` (with the debounced `searchDebounceRef` cleanup)
- `handleSortFieldChange`, `handleSortDirectionChange`, `handleGroupingStrategyChange`
- `clearAllFilters` callback
- `activeFilterCount`, `activeFilterLabel`, `hasActiveFilter` derived values

**Hook signature**:
```ts
export function useQueueFilters(allItems: ReviewItem[]): UseQueueFiltersResult
// internally calls useFilterState(FILTER_URL_KEYS)
```

**Tests** (`useQueueFilters.test.ts`):
- Initial state from URL: `?priority=1&severity=high` seeds correct Sets.
- `clearAllFilters` resets all Sets and URL keys to defaults.
- `handleFilterBySeverity` cycles neutral → include → exclude → neutral (3 calls).
- `handleSearchTextChange` debounces the URL write (use fake timers).
- `sortField` defaults to `DEFAULT_SORT_FIELD` ("severity"), not "default".

### Story 2: Extract `useQueueDecisions`

**Goal**: Pull decision runner, skip/undo, locally-resolved bookkeeping, `runDecision`, `skipDenseRow`, and the elsewhere-watcher into `queue/useQueueDecisions.ts`.

**Files changed**:
- Create `web-app/src/components/sessions/queue/useQueueDecisions.ts`
- Create `web-app/src/components/sessions/queue/__tests__/useQueueDecisions.test.tsx`
- Edit `web-app/src/components/sessions/ReviewQueuePanel.tsx`

**What moves**:
- `useDecisionRunner()` call and `decisions` variable
- `locallyResolved` ref
- `skippedAsks` ref
- `liveItems` ref + its assignment
- `useSkipUndo({ commit, isQueued })` call
- The `elsewhere`/`setElsewhere` state and its two `useEffect`s
- `runDecision` helper function
- `skipDenseRow` function

**Hook signature**:
```ts
export function useQueueDecisions(opts: {
  density: QueueDensityMode;
  items: ReviewItem[];
  allItems: ReviewItem[];
  acknowledgeSession: (id: string) => Promise<void>;
  onAcknowledged?: (id: string) => void;
  onSkipSession?: (id: string) => Promise<void>;
  approveRequest: (id: string) => Promise<void>;
  denyRequest: (id: string) => Promise<void>;
}): UseQueueDecisionsResult
```

**Tests** (`useQueueDecisions.test.tsx`):
- `runDecision` calls `approveRequest` and resolves, calling `acknowledgeSession` once the approve lands.
- `skipDenseRow` adds the session to `skipUndo.hiddenIds` and focuses the next row.
- Elsewhere watcher: items leaving `allItems` without being in `locallyResolved` trigger the `elsewhere` notice.
- Double-submit guard: a second `runDecision` while one is in-flight is a no-op.

### Story 3: Extract `DenseQueueBody`

**Goal**: Pull the dense-only JSX assembly (live region, undo snackbar, tier lists with `ReviewQueueRow`, `QueueListTray`) into `queue/DenseQueueBody.tsx`.

**Files changed**:
- Create `web-app/src/components/sessions/queue/DenseQueueBody.tsx`
- Edit `web-app/src/components/sessions/ReviewQueuePanel.tsx`

**What moves**:
- `<QueueLiveRegion message={roving.announcement} version={roving.announcementVersion} />` (line ~1547)
- `<QueueUndoSnackbar ... />` (line ~1549)
- The `density === "dense"` branch in `renderQueueItem` that returns `<ReviewQueueRow>` (lines ~1329–1337)
- The `denseList` helper and dense-aware `renderTierItems` call site in the item-list area
- `<QueueListTray ... />` (line ~2025)

**Component signature**:
```tsx
interface DenseQueueBodyProps {
  items: ReviewItem[];
  currentIndex: number;
  roving: ReturnType<typeof useRovingRows>;
  inlineActions: boolean;
  focusedSessionIdRef: React.MutableRefObject<string | null>;
  autoResolvedRules: Record<string, string>;
  renderItemActions: (item: ReviewItem, autoResolved: boolean, ruleName?: string, approvalId?: string) => React.ReactNode;
  needsDecisionItems: ReviewItem[];
  informationalItems: ReviewItem[];
  groupedNeedsDecision: ReturnType<typeof groupTierItems>;
  groupedInformational: ReturnType<typeof groupTierItems>;
  indexById: Map<string, number>;
  skipUndo: ReturnType<typeof useSkipUndo>;
  elsewhere: SkipNotice | null;
  setElsewhere: (n: SkipNotice | null) => void;
  writeGate: WriteGate;
  decisions: ReturnType<typeof useDecisionRunner>;
  onSkipDenseRow: (item: ReviewItem) => void;
  onDecide: (item: ReviewItem, approvalId: string, verdict: "approve" | "deny") => void;
  onOpen: (id: string) => void;
}
```

Note: `renderItemActions` stays in the panel as a local function for now (it still has legacy paths). `DenseQueueBody` receives it as a prop for the `actions` prop of `ReviewQueueRow`. This avoids moving the legacy `renderItemActions` body in this PR.

### Story 4: Wire up and verify

**Goal**: Confirm all tests pass, line count is below 1850, and jscpd gate is clean.

**Steps**:
1. `cd web-app && bunx jest --no-coverage` — all panel and queue tests green.
2. `bun run lint:duplicates` — jscpd threshold 0.14% not exceeded.
3. `wc -l web-app/src/components/sessions/ReviewQueuePanel.tsx` — below 1850.
4. `make quick-check` — green.

## Ordering

Stories 1 and 2 can be developed in parallel (no dependency between them). Story 3 depends on Story 2 (`DenseQueueBody` takes the skip/decision callbacks returned by `useQueueDecisions`). Story 4 is last.

## Risk Register

| Risk | Likelihood | Mitigation |
|---|---|---|
| `renderItemActions` prop interface too wide | Medium | Use a render-prop / callback to keep it opaque from `DenseQueueBody`'s perspective |
| Circular import between `queue/` files | Low | `useQueueDecisions` only imports from `queue/` primitives it already knows about |
| jscpd regression if two hook files share boilerplate patterns | Low | Each hook is under 150 lines; stay above minLines/minTokens threshold |
| Panel still exceeds `revive file-length-limit` (1000 lines) | Certain (pre-existing) | Document as pre-existing; this PR does not worsen it |
| Test mocks need updating for new hook boundaries | Medium | New hooks are thin wrappers; existing mocks cover their dependencies |

## Deviations from the plan (recorded at verification)

- **Story 3 split.** `renderItemActions` still closes over panel state, so the panel builds the rows and passes the
  list to `DenseQueueBody` as `children`. The body renders the list and tray; the live region and Undo snackbar are
  `DenseQueueAnnouncements` (same file), rendered above the header to keep Undo's place in the tab order.
- **Layout-flip remount not changed.** Keeping nodes mounted across a `review_queue_dense_layout` flip needs extra
  `display: contents` wrappers at legacy density, which breaks the identical flag-off output requirement. Follow-up.
