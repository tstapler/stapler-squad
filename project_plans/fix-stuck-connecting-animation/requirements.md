# Requirements: fix-stuck-connecting-animation

## Problem Statement

The "Connecting \<session-title\>..." loading animation in `ConnectingPlaceholder` persists
indefinitely for sessions that are not displaying the terminal tab. The animation is intended
to show that a live terminal connection is being established, but it appears (and stays) even
when:

1. A session pane is on a non-terminal tab (Info, Logs, Backlog, Files, etc.)
2. A `TerminalOutput` component is therefore never mounted for that pane
3. `terminalConnectionStatus.ts`'s store has no entry for that session ID → the default
   fallback is `"connecting"` → `ConnectingPlaceholder` shows the animation forever

The screenshot (`1796095654752-3554479980-11095.png`) shows Window 3 in a multi-pane grid
where ALL visible sessions show "Connecting…", consistent with a cold-window scenario where
most or all panes are not on the terminal tab.

## Scope

- **In scope**: Fixing `ConnectingPlaceholder` so it only shows the animation when the
  terminal tab is active for a given pane, and clearing stale "connecting" state when a
  user switches away from the terminal tab.
- **In scope**: Fixing `connectingSessionsFor` in `page.tsx` to filter sessions by active tab.
- **In scope**: Ensuring `terminalConnectionStatus` store state is set to "connected" (or
  removed in a non-defaulting way) when a session's terminal unmounts cleanly.
- **Out of scope**: Changing the terminal stream connection logic or timing.
- **Out of scope**: Changes to how `TerminalOutput` itself loads.

## Acceptance Criteria

1. Sessions whose pane is showing a non-terminal tab (info, logs, backlog, files, diff, vcs,
   browser, artifacts, summary) must NOT show the "Connecting…" overlay.
2. When a user switches a pane from the terminal tab to another tab, the "Connecting…"
   overlay disappears immediately (not after a timeout).
3. When a user switches a pane back to the terminal tab, the "Connecting…" overlay reappears
   only if the terminal is still establishing its connection (not yet received first output for
   a cold mount, or after a disconnect).
4. The fix does not break existing behavior: sessions on the terminal tab that are genuinely
   connecting still show "Connecting…" until the terminal receives first output.
5. The fix does not break existing behavior: sessions on the terminal tab that fail to connect
   after 5 attempts still transition to the "failed" / Retry state.
6. The overlay never appears for `shellId` or `isExternal` sessions (they already skip
   `setTerminalConnectionStatus` by guard; this must remain the case).
7. Unit tests cover the corrected filter logic in `connectingSessionsFor` or equivalent.

## Notes

- `LeafPane.activeTab: SessionDetailTab` is already in the pane state tree; `getMountedLeaves`
  returns `LeafPane[]` which includes `activeTab`. The filter only needs to check
  `leaf.activeTab === "terminal"`.
- The secondary cleanup path (when `TerminalOutput` unmounts it calls
  `clearTerminalConnectionStatus`, which removes the entry and causes it to default back to
  `"connecting"`) contributes to the bug when the user switches tabs. A "connected-by-default
  for unmounted" or sticky status approach would also address this secondary path.
