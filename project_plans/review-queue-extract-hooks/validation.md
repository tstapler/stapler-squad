# Validation: review-queue-extract-hooks

**Date**: 2026-12-24
**Type**: Adversarial review of plan.md

## Adversarial Findings

### Finding 1: `renderItemActions` prop-threading complexity is understated

**Claim in plan.md**: "`renderItemActions` stays in the panel as a local function; `DenseQueueBody` receives it as a prop."

**Problem**: `renderItemActions` is a 140-line function inside the panel that closes over ~12 pieces of state: `dense`, `writeGate`, `decisions`, `locallyResolved`, `runDecision`, `approveRequest`, `denyRequest`, `setRuleSaved`, `setActiveRuleItemId`, `generateRule`, `setIsCreatePrOpen`, `createPrTriggerRef`, `track`, `liveSessionByItemId`, `multiPrUi`, `enterpriseHosts`, `skipDenseRow`, and `skipUndo`. After extracting `useQueueDecisions`, several of those captured values come from the hook return, not panel-local state — which means `renderItemActions` itself must be rebuilt or moved after Story 2 lands. If it stays in the panel as a closure, the panel still captures ~12 variables anyway; it just delegates some to the hook. The plan correctly defers moving `renderItemActions` body, but it must be explicitly noted that the dense-behavior callback in `DenseQueueBody` will re-enter the panel via the render prop — this is not a "clean" boundary yet.

**Resolution**: Accepted as a known limitation; plan.md's "Note" already acknowledges this. Document explicitly in plan that Story 3 is a partial extraction that moves the outer JSX assembly but not `renderItemActions` itself — that is a follow-up. Add a risk entry for "renderItemActions closure rebuild on merge with Story 2."

### Finding 2: `SortField` type definition must move with `useQueueFilters`

**Claim**: `useQueueFilters` moves the filter state.

**Problem**: `SortField` type (`type SortField = "default" | "severity" | "priority" | "age" | "diffSize" | "name"`, line 165) is defined panel-locally and consumed by `useQueueFilters`. Moving the hook without the type definition causes a compilation error. `FILTER_URL_KEYS`, `DEFAULT_SORT_FIELD`, `SORT_FIELDS`, `REVIEW_GROUPING_STRATEGIES`, `SEVERITY_FILTER_VALUES`, `KNOWN_RISK_LEVELS`, `UNRECORDED_SEVERITY` are all panel-local constants consumed by the hook.

**Resolution**: The hook file must export `SortField` and all the filter-dimension constants; the panel re-imports them. Plan updated with this note.

### Finding 3: `allFilteredItems` depends on filter state AND items

**Claim**: `useQueueFilters` can be a standalone hook.

**Problem**: `allFilteredItems` (lines 553–666) is a useMemo that takes every filter Set AND `allItems`. Placing `allFilteredItems` inside `useQueueFilters` creates a dependency on `allItems` passed in — which is correct per the proposed signature — but the hook also needs `liveSessionByItemId` and `multiPrUi` from `useSessionMultiPR`. These are panel-level values derived from contexts. If `allFilteredItems` stays in the panel (outside the hook), there is no issue; if it moves into the hook, the hook gains 3 more parameters.

**Resolution**: Recommended — leave `allFilteredItems` in the panel (it depends on context values beyond the filter dimension). The hook returns filter state and handlers only; the panel computes `allFilteredItems` from the hook's state plus its context values. This is the simpler boundary. Plan updated.

### Finding 4: Dense identity test proves byte-identity only for `density="legacy"`

**Claim**: "flag-off (legacy) output must remain byte-identical with the pre-refactor output. The existing dense identity test covers this."

**Problem**: The existing identity test (`ReviewQueuePanel.dense.test.tsx:66`) compares `density=legacy` to default-prop render. It does NOT exercise the dense render path for identity. Any regression in the dense path (e.g., a prop-threading bug) would not be caught by this test — it would only appear as a behavioral failure in the dense-specific subtests.

**Resolution**: The behavioral tests in the dense test file (`it("dense renders rows in a list with the legacy testids", ...)`) do cover the dense path. The plan's claim is narrowed: "flag-off byte-identity is proven by the identity test; dense behavioral correctness is covered by the dense-path subtests." New tests added for `useQueueDecisions` and `useQueueFilters` provide additional coverage. No gap that blocks proceeding.

### Finding 5: `revive file-length-limit` gate fires at 1000 lines (pre-existing)

**Claim**: The panel "is well past" the gate.

**Verification**: The gate fires on the last line of the file (`revive` appends findings at the declaration line; `file-length-limit: 1000`). The panel at 2130 lines already trips it. After extraction (~1795 lines), it still trips it. The plan correctly notes this as pre-existing. CI passes today because the complexity gate uses `--new-from-rev=origin/main`, meaning a file that already exceeds the limit before this PR is not newly failing it. This holds only if the extraction does not add net-new lines to the file beyond the pre-existing violation level.

**Resolution**: Confirmed as pre-existing. No action needed.

### Finding 6: `useQueueDecisions` receives `approveRequest`/`denyRequest` via options — but these change identity every render

**Claim**: The hook signature accepts `approveRequest` and `denyRequest` from ApprovalsContext.

**Problem**: Context callbacks are typically stable (useCallback-wrapped by the context), but if they aren't, passing them as options causes the hook's internal `useCallback`s to re-fire on every render. The existing pattern in the panel passes them into inline `onClick` handlers without stability issues because the panel re-renders infrequently. Inside a hook, they should be wrapped in a ref (like `liveItems.current`) to avoid stale-closure issues.

**Resolution**: The `runDecision` callback in the hook should capture `approveRequest`/`denyRequest` via a live-ref pattern (same pattern as `liveItems.current` already used in `useSkipUndo`). Document this in plan Story 2 implementation notes.

## Conclusions

No plan-blocking issues found. Six findings resolved:
1. Render-prop boundary acknowledged as partial extraction — acceptable.
2. `SortField` and filter constants must be exported from `useQueueFilters.ts`.
3. `allFilteredItems` stays in panel — cleaner boundary.
4. Identity test scope clarified — no coverage gap.
5. Pre-existing `file-length-limit` trip — confirmed not worsened.
6. Live-ref pattern for context callbacks in `useQueueDecisions`.

The plan is validated and ready for implementation.
