# Research: Mobile Session Delete Fix

## Pane System Architecture (mobile rendering)

`getMountedLeaves` in `paneUtils.ts` takes `isNarrow` as a parameter. When `true`, it only returns leaves for the focused pane's subtree via `narrowVisibleChild`. This means only ONE pane is ever rendered on mobile — the one that contains `focusedPaneId`.

`isNarrow = isMobile || isFoldable` is computed in `page.tsx` from `useViewport()`.

## Delete Flow (traced end-to-end)

```
User taps delete
  → SessionActionsOverflow dialog → onConfirm
  → cockpit.onDeleteSession(sessionId)         // CockpitActionsContext
  → handleDeleteSession(sessionId) in page.tsx
      → if selectedSessionId === sessionId: closeSession() [sets selectedSession null, updates URL]
      → await deleteSession(sessionId)
          → DELETE /api/... → response.success
          → dispatch(removeSession(id))         // sessionsSlice.ts removes from Redux
  → React re-renders: sessions prop changes
  → usePaneReducer re-validation effect fires:
      validIds = sessions without deleted id
      hasStale = true (focused pane still has old sessionId)
      repairedRoot = validateAndRepair(root, validIds)
          → focused leaf: sessionId → null       ← fix works
      dispatch RESTORE_LAYOUT with { ...state, root: repairedRoot }
          ↑ state.focusedPaneId UNCHANGED        ← BUG: still points to detail pane
  → mobile: narrowVisibleChild renders detail pane (now sessionId=null → "Empty")
  → session list pane is hidden, user stuck
```

## Key Finding: `findLeaf` and `getAllLeaves` already imported in `usePaneReducer.ts`

`usePaneReducer.ts` already imports `getAllLeaves` and `findLeaf` from `paneReducer.ts`. Both are needed for the fix and require no new imports.

```typescript
import { paneReducer, initialPaneState, getAllLeaves, findLeaf } from "./paneReducer";
```

## Why not fix in `handleDeleteSession` (page.tsx)?

`handleDeleteSession` runs before the Redux store update and before the re-validation effect fires. Dispatching `FOCUS_PANE` there would race with the `RESTORE_LAYOUT` from the re-validation effect, potentially losing the focus redirect.

The re-validation effect is the correct and only place that knows a pane's sessionId was just nullified by delete — this is where the focus should be corrected.

## Why not make the fix mobile-only?

Redirecting focus to session-list when the focused detail pane loses its session is correct behavior on both mobile and desktop:
- Mobile: **critical** — session-list pane is otherwise hidden
- Desktop: benign — both panes visible; focus shifts from empty detail to session-list (reasonable UX)

Keeping the fix unconditional avoids threading `isNarrow` into `usePaneReducer` (which would add a viewport dependency to a pure-pane module) while still solving the mobile bug.

## Proposed Fix (minimal)

In `usePaneReducer.ts` lines 83-103, after computing `repairedRoot`, compute a new `focusedPaneId`:

```typescript
const repairedRoot = validateAndRepair(state.root, validIds);

// If the focused pane's session was deleted, redirect focus to the session-list pane.
const focusedLeaf = findLeaf(state.root, state.focusedPaneId);
const focusedWasRepaired =
  focusedLeaf !== null &&
  focusedLeaf.sessionId !== null &&
  !validIds.has(focusedLeaf.sessionId);
const repairedLeaves = getAllLeaves(repairedRoot);
const newFocusedPaneId = focusedWasRepaired
  ? (repairedLeaves.find((l) => l.viewKind === "session-list")?.id ?? state.focusedPaneId)
  : state.focusedPaneId;

dispatch({
  type: "RESTORE_LAYOUT",
  state: { ...state, root: repairedRoot, focusedPaneId: newFocusedPaneId },
});
```

If there is no session-list pane in the tree (pre-tiling layout guard already handles this in the restore path), `state.focusedPaneId` is kept as a safe fallback.

## Tests Needed

1. **Unit test** in `usePaneReducer` or `paneReducer` test: deleting the focused session redirects focus to the session-list pane.
2. **Unit test**: deleting a non-focused session does NOT change `focusedPaneId`.
3. **E2E test** (mobile viewport): delete the only session → session-list pane is visible afterward.

## Related Code

- `web-app/src/lib/pane/paneUtils.ts:108-116` — `getMountedLeaves` / `narrowVisibleChild`
- `web-app/src/lib/pane/usePaneLayout.ts:9-27` — `validateAndRepair`
- `web-app/src/lib/pane/usePaneReducer.ts:83-103` — re-validation effect (fix here)
- `web-app/src/lib/pane/paneReducer.ts:89-94` — `FOCUS_PANE` action (alternative dispatch path, not needed for this fix)
