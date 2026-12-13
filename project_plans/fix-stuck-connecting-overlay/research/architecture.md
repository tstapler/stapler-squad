# Architecture Research: fix-stuck-connecting-overlay

## Prior Analysis
No prior hotspot/architecture analysis found specifically for `ConnectingPlaceholder` or `terminalConnectionStatus`. The `multi-window` research at `project_plans/multi-window/research/architecture.md` covers window keep-alive but was not read (out of scope here).

## Tech Debt Disposition
**Disposition: Extend as-is** — The touched components (`ConnectingPlaceholder`, `terminalConnectionStatus.ts`, `page.tsx`) are small, focused, and do not violate SOLID/Clean Architecture principles. The fix does not deepen any existing structural violation. The global module-level store pattern for `terminalConnectionStatus` is intentional (avoids Context re-renders); we extend it, not replace it.

## Data Flow: Terminal Connection Status

```
TerminalOutput (mount)
  → isLoadingInitialContent = !warmRef.current   [true for cold sessions]
  → useTerminalSizing: ResizeObserver → onTerminalResized
      → if containerWidth > 0 AND cached dims: connect immediately
      → else: wait 50ms after last resize event → connect
  → setTerminalConnectionStatus(sessionId, "connecting"|"connected"|"failed", retry)
  
terminalConnectionStatus.ts (module-level Map)
  → setTerminalConnectionStatus() writes to Map, notifies listeners
  → useTerminalConnectionStatuses(sessionIds) reads Map, defaults missing to "connecting"
  
ConnectingPlaceholder
  → useTerminalConnectionStatuses(session ids in this window)
  → renders overlay for any session not "connected"
  
WindowKeepAliveHost
  → renders ConnectingPlaceholder for every window, active or not
  → passes active:false for background windows
```

## Root Cause: Two Failure Paths

### Path 1: Hidden DOM Prevents ResizeObserver
Background windows have `hidden` and `inert` attributes applied. `ResizeObserver` does not fire for hidden elements in browsers — `containerWidth` stays at 0, cached dimensions fast-path is blocked (requires `containerWidth > 0`), `onTerminalResized` never fires, `hasInitiatedConnectionRef` stays false, `connect()` is never called, `setTerminalConnectionStatus` is never called with "connected", the global store entry stays absent (defaults to "connecting").

**Result**: The overlay persists forever for cold sessions in background windows.

### Path 2: Default "connecting" for Unmounted Sessions  
`useTerminalConnectionStatuses` defaults missing entries to `"connecting"` (line 44). If a `TerminalOutput` for a session has NOT yet published any status (e.g. the component just mounted and hasn't initiated connection), the placeholder already shows "Connecting..." This is intentional for the brief initial flash on the active window, but is unbounded for background windows where the terminal mount succeeds but ResizeObserver never fires.

## Architectural Patterns

### Option A: Suppress Overlay for Inactive Windows (Recommended)
**Where**: `ConnectingPlaceholder` already receives `active: boolean`. Add an early-return or CSS when `!active`.  
**Tradeoff**: Background window sessions never show a connecting overlay, even if they are genuinely trying to connect. The visual feedback only appears when the window becomes active.  
**Risk**: Low. The overlay is purely cosmetic — it doesn't affect connection semantics. The connection still proceeds in the background (or is deferred until focus, which is acceptable).

### Option B: Use `windowActive` to Defer Connection
**Where**: In `TerminalOutput`, gate the size-stability wait on `windowActive`. When `windowActive=false`, skip the connection entirely. When the window becomes active, trigger the ResizeObserver-driven flow normally.  
**Tradeoff**: Background sessions are NEVER connected until activated, which saves server resources but changes connection semantics (a background session that completes work in the background won't stream output until activated).  
**Risk**: Medium — changes when the terminal stream is established, may break scenarios where background session completion is monitored.

### Option C: Synthetic Size Injection for Hidden Panes  
**Where**: In `useTerminalSizing`, when `containerWidth === 0` and `windowActive === false`, inject a synthetic size from cached dimensions to allow connection.  
**Tradeoff**: Background sessions connect but are not displayed. Keeps connection semantics intact.  
**Risk**: Medium — may cause resource usage for sessions the user never visits.

### Option D: Timeout on "connecting" Status
**Where**: In `terminalConnectionStatus.ts`, add a per-entry timestamp; `useTerminalConnectionStatuses` returns `"connected"` (or a new `"deferred"`) after N seconds of no update.  
**Tradeoff**: Globally changes what "no status" means after a timeout.  
**Risk**: Medium — could suppress real connecting overlays for genuinely slow connections.

## Recommended Architecture

**Option A (suppress overlay for inactive windows)** is the minimal-risk fix: it correctly mirrors what `useConnectingAnnouncements` already does (guards on `active`), requires a 1-line change in `ConnectingPlaceholder`, and doesn't change connection semantics at all.

**Combined with**: Ensuring the overlay reappears correctly when the window becomes active — which works automatically because `active` is a React prop that re-renders when the user switches windows.

## Integration Points
- `page.tsx`: passes `connectingSessionsFor(w.paneState)` and `active` to `ConnectingPlaceholder` via `renderConnecting`. No changes needed here.
- `WindowKeepAliveHost.tsx`: passes `{ active }` to `renderConnecting`. Already correct.
- `ConnectingPlaceholder.tsx`: add `if (!active && allPending) return null` guard.
- `terminalConnectionStatus.ts`: no changes needed for Option A.

## Event-Command-Policy Table (not applicable)
This is a simple UI rendering fix with no domain events, policies, or multi-actor business logic.
