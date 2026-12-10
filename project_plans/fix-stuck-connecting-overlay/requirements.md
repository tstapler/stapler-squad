# Requirements: fix-stuck-connecting-overlay

## Problem Statement

When viewing the sessions page with multiple sessions visible (especially on mobile / remote access), all session-detail panes display a persistent "Connecting {session-title}…" full-pane overlay. This overlay gets stuck indefinitely on sessions that are not the currently active/focused session, even when the user has no intent to interact with those background sessions. The expected behavior is that the connecting animation only shows briefly for the actively-needed session, or not at all for sessions that are in background windows.

## Observed Behavior

- Screenshot shows many sessions (10+) simultaneously displaying "Connecting {title}..." text in a grid view
- This occurs via the remote access port (`:8444`) on mobile
- The overlay is `ConnectingPlaceholder` (`web-app/src/components/window/ConnectingPlaceholder.tsx`), rendered per-window by `WindowKeepAliveHost`
- It covers the entire window pane (`position: absolute; inset: 0; background: <bg-color>`)
- Text format is exactly "Connecting {title}..." which matches `ConnectingPlaceholder`'s `placeholderItem`

## Root Cause (Identified)

**Primary:** `terminalConnectionStatus.ts` defaults any session-detail pane with no published status to `"connecting"` (`entries.get(id)?.status ?? "connecting"`). `TerminalOutput` only clears this to `"connected"` once the first terminal output frame arrives. For sessions in background windows (`windowActive=false`) or windows awaiting size stability (the DOM layout hasn't settled for hidden panes), the initial connection may be permanently deferred — `isWaitingForStableSize` never resolves for invisible panes because `ResizeObserver` does not fire reliable sizes for `hidden`/`inert` DOM subtrees.

**Secondary:** `ConnectingPlaceholder` renders as a full-pane opaque overlay with no timeout. Once stuck, it never self-clears. There is no mechanism to suppress or time-limit the overlay for background (non-active) windows.

## Acceptance Criteria

1. Sessions in non-active (background/keep-alive) windows must NOT show a persistent "Connecting…" overlay; the placeholder should be suppressed or have a maximum display duration.
2. When the user switches to a window, its sessions may show "Connecting…" briefly (< 3 s under normal conditions) but must resolve to either connected state or a clear error/retry UI.
3. On mobile remote access, selecting a single session and viewing it must not be blocked by connecting overlays from sibling sessions in other windows.
4. A session that the user has never viewed (cold terminal, never focused) must not cause its window to appear permanently covered by the connecting overlay.
5. Existing behavior — brief "Connecting…" flash for genuinely cold terminals before first output arrives — is preserved for the ACTIVE window.
6. All existing `ConnectingPlaceholder` and `terminalConnectionStatus` unit tests continue to pass.

## Target User

Users of stapler-squad's session grid on mobile remote access (`:8444`) with 2+ sessions visible simultaneously. Primarily occurs when the keep-alive layout is active, rendering background windows whose DOM is hidden or inert — preventing ResizeObserver from firing.

## Success Metrics

| Metric | Baseline (observable) | Target |
|--------|----------------------|--------|
| Background windows showing "Connecting…" on page load | 1 or more (observable in screenshot; exact count varies by session count) | 0 |
| Existing `ConnectingPlaceholder` unit tests pass | 7 passing | 7 passing (no regressions) |
| Active window shows overlay for cold sessions | Yes (correct behavior) | Yes (preserved) |

The < 3 s in AC 2 is **aspirational** (not a hard performance target): it reflects the expected behavior of the existing terminal connection lifecycle once the overlay suppression is in place, not a new SLA requiring measurement infrastructure.

## Root Cause Validation

The root cause chain was validated by code tracing through 4 specific files (not by reproducing the bug with instrumentation — that would require mobile hardware and network setup):

1. `WindowKeepAliveHost.tsx:110` — renders `ConnectingPlaceholder` for every window, passing `active: false` for background windows
2. `useTerminalSizing.ts` — `ResizeObserver` doesn't fire for `hidden`/`inert` DOM → `isWaitingForStableSize` stays `true` → `connect()` never called
3. `TerminalOutput.tsx` — `connectionStatus = "connecting"` while `isLoadingInitialContent` is true; only clears to "connected" on first terminal output frame
4. `terminalConnectionStatus.ts:44` — `entries.get(id)?.status ?? "connecting"` defaults absent entries to "connecting"

**Risky assumption**: This is the only code path causing the stuck overlay. If there is a second cause (e.g., the window is not `hidden`/`inert` but still fails to trigger ResizeObserver on mobile), the fix reduces but does not eliminate the bug. The validation test suite (AC 6) guards against regressions but cannot detect this assumption failure without mobile device testing.

## Out of Scope

- Fixing actual network-level terminal connection failures (that is covered by the retry/failed UI)
- Changing how the terminal pool warm/cold logic works
- Performance of the terminal stream protocol itself
