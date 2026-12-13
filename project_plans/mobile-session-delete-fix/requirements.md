# Requirements: Mobile Session Delete Fix

## Item
**Title:** Deleting an item that is the only session on mobile doesn't actually seem to remove it  
**Category:** bugfix  
**Priority:** P3

## Problem Statement

On mobile (narrow viewport), deleting the only session leaves the user stuck on an empty session-detail pane instead of navigating back to the session-list pane. The session IS deleted from the data store, but the UI fails to reflect this because the pane focus is not redirected.

On desktop both panes are always visible, so the stale focus is not user-visible. On mobile only the focused pane is rendered (via `getMountedLeaves`/`narrowVisibleChild` in `paneUtils.ts`), so the user ends up looking at a blank "Empty" detail pane and can't easily return to the session list.

## Root Cause

`usePaneReducer.ts` lines 83–103: the re-validation effect calls `validateAndRepair` to nullify stale session IDs in the pane tree, but dispatches `RESTORE_LAYOUT` with `...state` unchanged as the base — meaning `focusedPaneId` stays pointing to the now-empty session-detail pane. On mobile, `narrowVisibleChild` renders whichever half of the split contains `focusedPaneId`, so the session-list pane is hidden and the user sees nothing.

## Acceptance Criteria

1. After deleting the only/last session on a mobile viewport, the UI automatically shows the session-list pane (no empty detail pane).
2. After deleting a session that is currently focused on mobile (even when other sessions remain), the UI navigates to the session-list pane.
3. On desktop the behavior is unchanged — focus may optionally redirect to the session-list pane, but both panes remain visible so there is no regression either way.
4. The fix does not break pane layout persistence (localStorage round-trip).
5. No regression in the restore-layout path (initial load with saved layout).

## Scope

- **In scope:** `web-app/src/lib/pane/usePaneReducer.ts` re-validation effect; possibly helper import from `paneReducer.ts`.
- **Out of scope:** Server-side delete logic, Redux session store, `deleteSession` API call, `handleDeleteSession` in `page.tsx` (those work correctly).

## Files of Interest

| File | Relevance |
|---|---|
| `web-app/src/lib/pane/usePaneReducer.ts:83-103` | Re-validation effect — where the fix lives |
| `web-app/src/lib/pane/usePaneLayout.ts:9-27` | `validateAndRepair` — nullifies stale sessionIds |
| `web-app/src/lib/pane/paneReducer.ts` | `getAllLeaves`, `findLeaf`, `FOCUS_PANE` action |
| `web-app/src/lib/pane/paneUtils.ts:108-116` | `getMountedLeaves`/`narrowVisibleChild` — mobile rendering gate |
| `web-app/src/app/page.tsx:419-435,243-244` | `handleDeleteSession`, `isNarrow` |
