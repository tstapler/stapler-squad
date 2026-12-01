# Plan: fix-stuck-connecting-animation

## Implementation Plan

### Change 1 — Filter `connectingSessionsFor` by `activeTab` (PRIMARY FIX)

**File:** `web-app/src/app/page.tsx`  
**Lines:** 246–253

Add `&& leaf.activeTab === "terminal"` to the `flatMap` predicate:

```diff
 const connectingSessionsFor = useCallback(
   ({ root, focusedPaneId }: NamedWindow["paneState"]) =>
     getMountedLeaves(root, focusedPaneId, isNarrow).flatMap((leaf) =>
-      leaf.viewKind === "session-detail" && leaf.sessionId
+      leaf.viewKind === "session-detail" && leaf.sessionId && leaf.activeTab === "terminal"
         ? [{ id: leaf.sessionId, title: getSessionTitle(leaf.sessionId) ?? leaf.sessionId.slice(0, 8) }]
         : [],
     ),
   [getSessionTitle, isNarrow]
 );
```

This is a one-line change. `leaf.activeTab` is already present on `LeafPane` and returned by
`getMountedLeaves`; no new data needs to be threaded anywhere.

**Why this fixes all three paths:**
- Path A: sessions on non-terminal tabs are simply excluded from the placeholder's input.
- Path C: when a user switches away from the terminal tab, the pane's `activeTab` changes to
  the new tab; `connectingSessionsFor` re-runs (it's a `useCallback` whose deps include
  the pane state implicitly via `getMountedLeaves`) and the session drops out of the list,
  collapsing the overlay immediately.
- Path B (the "connecting" default): irrelevant once sessions on non-terminal tabs never reach
  `useTerminalConnectionStatuses`.

### Change 2 — Unit test covering `activeTab === "terminal"` guard

**File:** `web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx`  
(or a co-located `page.test.tsx` / `connectingSessionsFor.test.ts` if the helper is extracted)

Add a test: when a session's pane has `activeTab !== "terminal"`, the session must NOT appear
in the sessions list passed to `ConnectingPlaceholder`, and the placeholder must not render.
This can be a unit test of the filter logic directly (if extracted) or an integration test of
the hook that drives the placeholder.

The simplest approach: add a test case to the existing `ConnectingPlaceholder.test.tsx` that
passes an empty `sessions={[]}` (simulating a non-terminal-tab state) and asserts the component
returns null — this is already covered by the "connected before 1s" case, so the new test
should be at the `connectingSessionsFor` callsite level (page-level hook or extracted helper).

### What is NOT changed

- `terminalConnectionStatus.ts`: the "connecting" default for missing entries remains. It is
  the correct default for the cases where TerminalOutput IS mounted and hasn't published yet.
  Changing it to "connected" would break the legitimate connecting animation for cold terminals.
- `TerminalOutput.tsx`: the cleanup path (`clearTerminalConnectionStatus` on unmount) remains.
  With the primary fix, clearing the status when switching tabs is harmless because the session
  is no longer in the placeholder's input list while on a non-terminal tab.
- No backend changes.

## Adversarial Review

**Q: Does `getMountedLeaves` re-run when `activeTab` changes?**  
`connectingSessionsFor` takes `paneState` as an argument and is called on every render of the
window. `paneState` includes the full pane tree (via `getMountedLeaves`), which carries
`activeTab` on each `LeafPane`. When the user switches tabs, the pane state is updated via the
`SET_ACTIVE_TAB` reducer action, which causes the window to re-render, which causes
`connectingSessionsFor` to re-run with the updated `activeTab`. Confirmed by tracing the
reducer in `web-app/src/lib/pane/paneReducer.ts`. ✓

**Q: Does the `useCallback` dep array need updating?**  
`connectingSessionsFor` depends on `[getSessionTitle, isNarrow]`. The pane state is threaded
through the argument `{ root, focusedPaneId }`, so it isn't in the dep array — the callback
itself is stable; it just receives different arguments on each call. Adding
`leaf.activeTab === "terminal"` doesn't add any new closure captures. ✓

**Q: Does this break `WindowKeepAliveHost` background windows?**  
`WindowKeepAliveHost` calls `renderConnecting?.(w, { active })` for each window. `renderConnecting`
is `connectingSessionsFor` (passed as a prop). Background windows have their own pane states,
so the fix applies per-window correctly. A background window showing a non-terminal tab also
won't show the connecting overlay. This is the correct behavior — there's no point showing a
connecting animation for a window the user can't see on a non-terminal tab. ✓

**Q: What about the first render of a cold terminal?**  
When a user opens a session pane for the first time with `activeTab === "terminal"`, the
`TerminalOutput` hasn't yet published status. The filter passes (it IS on the terminal tab),
`useTerminalConnectionStatuses` returns `"connecting"` for the missing entry, and the placeholder
shows. `TerminalOutput` publishes `"connected"` on first byte. This path is unaffected. ✓

**Q: What if `activeTab` could ever be undefined/null for a leaf?**  
`createLeaf` in `paneUtils.ts` defaults `activeTab` to `"terminal"`. The pane state is always
initialized with a valid `SessionDetailTab`. The TypeScript type `SessionDetailTab` doesn't
include `undefined`. ✓

## Risk Assessment

- **Low risk.** One-line predicate change in a pure filter. The existing
  `ConnectingPlaceholder.test.tsx` covers the placeholder's rendering states; the new test
  covers the input-filtering logic.
- **Regression surface.** The only regression would be: hiding the connecting overlay for a
  session that IS on the terminal tab but somehow has `activeTab !== "terminal"`. Given the
  type safety above, this is not possible.
- **No backend deploy.** Frontend-only.

## Estimated Cost

| Phase | Cost class |
|-------|------------|
| Implementation (1-line change + test) | Trivial — single output wave |
| Human review | Standard PR review |
| CI (frontend unit tests, lint) | Low — no new packages, no backend |
