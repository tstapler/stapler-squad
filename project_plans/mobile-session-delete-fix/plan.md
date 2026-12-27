# Plan: Mobile Session Delete Fix

## Summary

One surgical edit in `usePaneReducer.ts`: after `validateAndRepair` nullifies a stale `sessionId` in the pane tree, also redirect `focusedPaneId` to the session-list pane if the focused pane was the one repaired. Two unit tests verify the before/after behavior.

## Implementation

### Task 1 — Fix `usePaneReducer.ts` re-validation effect

**File:** `web-app/src/lib/pane/usePaneReducer.ts`  
**Lines:** 83-103

Replace the re-validation `useEffect` body with:

```typescript
useEffect(() => {
    if (sessions === null) return;
    if (!restoredRef.current) return;
    if (!sessionsLoadedRef.current) return;

    const validIds = new Set(sessions.map((s) => s.id));
    const allLeaves = getAllLeaves(state.root);
    const hasStale = allLeaves.some(
      (l) => l.sessionId !== null && !validIds.has(l.sessionId)
    );
    if (!hasStale) return;

    const repairedRoot = validateAndRepair(state.root, validIds);

    // If the focused pane's session was deleted, redirect focus to the
    // session-list pane so mobile users aren't stuck on an empty detail pane.
    const focusedLeaf = findLeaf(state.root, state.focusedPaneId);
    const focusedWasRepaired =
      focusedLeaf !== null &&
      focusedLeaf.sessionId !== null &&
      !validIds.has(focusedLeaf.sessionId);
    const repairedLeaves = getAllLeaves(repairedRoot);
    const newFocusedPaneId = focusedWasRepaired
      ? (repairedLeaves.find((l) => l.viewKind === "session-list")?.id ??
         state.focusedPaneId)
      : state.focusedPaneId;

    dispatch({
      type: "RESTORE_LAYOUT",
      state: { ...state, root: repairedRoot, focusedPaneId: newFocusedPaneId },
    });
  }, [sessions]); // eslint-disable-line react-hooks/exhaustive-deps
```

No new imports needed — `findLeaf` and `getAllLeaves` are already imported from `./paneReducer`.

### Task 2 — Unit tests

Add two tests to the existing `usePaneReducer` test file (or `paneReducer.test.ts`):

1. **"redirects focus to session-list when focused session is deleted"**  
   Setup: state with a list pane + detail pane showing `sessionA`; `focusedPaneId` = detail pane id.  
   Act: re-validation effect fires with `sessions = []`.  
   Assert: dispatched `RESTORE_LAYOUT` has `focusedPaneId` = session-list pane id.

2. **"keeps focus unchanged when non-focused session is deleted"**  
   Setup: state with list pane + two detail panes; `focusedPaneId` = detail pane showing `sessionA`.  
   Act: re-validation fires with `sessions = [sessionA]` (`sessionB` deleted, `sessionB` was in the other unfocused pane).  
   Assert: dispatched `RESTORE_LAYOUT` has `focusedPaneId` unchanged (still the `sessionA` pane).

### Task 3 — E2E test (optional / stretch)

Add a Playwright spec in `tests/e2e/` with `isMobile: true` viewport:  
- Create session, navigate to it, delete it, assert session-list pane is visible.  
Annotate: `// @feature session:delete`.

## Adversarial Review

**Q: What if the pane tree has no session-list pane?**  
A: `repairedLeaves.find(l => l.viewKind === "session-list")` returns `undefined`; the `?? state.focusedPaneId` fallback keeps current focus. The pre-tiling layout guard in the restore-layout path already clears and resets such layouts (`clearPaneLayout()` + return), so this edge case shouldn't occur in production.

**Q: Does redirecting focus on desktop cause any regression?**  
A: On desktop both panes are visible regardless of `focusedPaneId`. The only observable change is which pane has the highlight/border. Moving focus to the session-list after a delete is reasonable UX and not a regression.

**Q: What about zoomed pane state?**  
A: `zoomedPaneId` is preserved in `...state`. If the zoomed pane was the one with the deleted session, it would now be zoomed and empty. This is a pre-existing edge case not introduced by this fix; the zoom pane's close button still works. A follow-up could also clear `zoomedPaneId` if it was repaired, but that's out of scope here.

**Q: Could the effect fire before sessions load on first render?**  
A: `sessionsLoadedRef.current` guard (`if (!sessionsLoadedRef.current) return`) already prevents this — the effect returns early until sessions have been seen as non-empty from the server.

**Q: Race between `handleDeleteSession`'s `closeSession()` (which updates URL/selectedSession) and this effect?**  
A: These are independent systems. `closeSession()` updates the legacy `selectedSession` state and URL; the pane re-validation effect updates pane focus in the pane system. Both can fire for the same delete without conflict.

## Estimate

This is a frontend-only, single-file fix (~10 added lines) with two unit tests. The change is mechanical and low risk.
