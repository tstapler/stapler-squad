# Feature Research: fix-stuck-connecting-overlay

## Existing Features in Codebase

### ConnectingPlaceholder (`web-app/src/components/window/ConnectingPlaceholder.tsx`)
- Receives a `sessions` list (each with `{id, title, status}`), filters to `status !== "connected"`, renders "Connecting {title}..." per pending item.
- Returns `null` when all sessions are connected.
- Has an `active` boolean prop — currently wired from `WindowKeepAliveHost` and passed to `useConnectingAnnouncements` for screen-reader announcements, but NOT used to suppress or gate the visual overlay itself.

### useConnectingAnnouncements (`web-app/src/lib/window/useConnectingAnnouncements.ts`)
- Already implements `if (!active) return;` to skip screen-reader announcements for non-active windows.
- Has a 1000ms delay before announcing "Still connecting..." — the accessibility layer already treats active/inactive windows differently.
- This pattern (guard on `active`) is the right model for suppressing the visual overlay too.

### Terminal Pool Warm/Cold
- `usePooledTerminal` manages warm/cold pool entries. A "warm" entry skips `isLoadingInitialContent` entirely.
- After first successful connection, `warmRef.current = true` (line 605 of TerminalOutput.tsx) — subsequent remounts of the same session skip the overlay.
- The overlay is therefore only problematic for cold (never-connected) sessions in background windows.

### Window Keep-Alive (`WindowKeepAliveHost.tsx`)
- Mounts ALL windows simultaneously with `hidden`/`inert` for background windows.
- Renders `renderConnecting?.(w, { active })` for every window, passing `active: false` for background windows.
- The `active` flag is already threaded to `ConnectingPlaceholder` but unused for overlay gating.

### Edge Cases and Failure Modes

1. **Race: session becomes active while overlay is suppressed**  
   If the overlay is suppressed for inactive windows, and the user switches to a window that hasn't connected yet, the overlay must appear immediately on activation. The fix must re-evaluate on `active` changes.

2. **Multi-session windows**  
   A single window can have multiple session-detail panes (split views). Each pane has its own `TerminalOutput` and publishes its own status. The overlay lists ALL pending sessions in the window — fixing the guard must handle the case where some sessions in a window are connected and others are not.

3. **Failed connections**  
   `connectionStatus === "failed"` (5+ connection attempts) is a distinct state. The overlay currently shows "Connecting..." for failed sessions too if `ConnectingPlaceholder` doesn't distinguish. Need to verify that `failed` sessions don't get stuck showing "Connecting..." text indefinitely.

4. **Session never focused (always background)**  
   If a session exists in a window the user never selects, its terminal never connects, so the pool entry never warms. If the overlay is suppressed for inactive windows, this is correctly hidden. When the user eventually focuses it, the brief connecting flash appears — expected.

5. **Warm pool entry after background reconnect**  
   If a background session loses its stream (server restart), it may attempt reconnect while inactive. The overlay suppression should still apply — the reconnect completes silently when it succeeds.

## Unstated User Needs

- Users want to see ALL session outputs at a glance in a grid view without each pane being blocked by its own overlay — the overlay should be an exception (brief flash on first focus), not the default state.
- Mobile remote access users are particularly sensitive: they can only see one window at a time, and the grid of "Connecting..." cards makes it look like the app is broken.
- Users don't care about background connections at all — they just want the session they're looking at to work.

## Comparable Industry Features

- **VS Code's "terminal not visible"**: VS Code defers terminal initialization until the tab is focused. No overlay is shown for background terminal tabs.
- **Browser tab lazy-loading**: Chromium's tab discarding: a tab that's suspended shows a reload icon, not a persistent "loading..." spinner on its thumbnail.
- **tmux windows**: Background tmux windows are not "connecting" — they're just not rendered. The connection exists but the display is not shown.
