# UX Research: fix-stuck-connecting-overlay

## Comparable UX Patterns

### VS Code Terminal Tabs
VS Code does NOT show any "connecting" state for background terminal tabs. When you switch to a tab, the terminal is already running (or restarts silently). The "tab not ready" state is communicated by the tab label (not the tab's content area). Background tabs are not covered by overlays.

### Browser Tab Loading Spinner
Browsers show a spinner on the tab favicon when a background tab is loading, NOT by covering the tab's content area with an overlay. The overlay is reserved for the foreground tab's new-page-load skeleton screen.

### tmux Window Switching
tmux does not show a "connecting" state for windows. All windows exist and can be interacted with; the multiplexer renders the terminal asynchronously. The mental model is: "each window is always present, just not visible."

### macOS Spaces
macOS Spaces shows the last-known screenshot of a Space's content in the spaces overview — never a "loading" overlay. The overlay/placeholder pattern is reserved for explicitly deferred or unloaded content.

## User Mental Model
Users of a session management grid expect each session card to show either:
1. Live terminal content (connected)
2. The last-known state (warm/cached)
3. A brief transition animation when THEY navigate to that session

They do NOT expect a persistent "Connecting..." overlay on sessions they haven't interacted with. The overlay creates a mental model of "broken" or "failed" sessions, not "not yet loaded." The word "Connecting" implies an ongoing network operation that the user can't control or dismiss.

## Job-to-be-Done Analysis
- **Functional job**: "Show me which sessions are actively doing work and let me switch to them quickly"
- **Emotional job**: "Make me feel in control — my sessions are running, I can trust the tool"
- **Social job**: "Show clients/team a professional grid of active work"

The stuck overlay fails all three: it blocks content, signals failure, and looks unprofessional in screenshots.

## Accessibility Requirements

### ARIA and Screen-Reader Impact
`useConnectingAnnouncements` already correctly gates announcements behind `active`. The screen reader never announces "Still connecting X" for a background window — this is the right behavior and must be preserved.

If the visual overlay is suppressed for inactive windows:
- Screen readers experience no change (announcements were already gated)
- Visual users see clean background windows (no overlay)
- When the window becomes active, the brief connecting animation (if any) is announced with the existing 1s delay

### Keyboard Navigation
No keyboard navigation impact — the overlay has `pointerEvents: none` (see `ConnectingPlaceholder.css.ts`), so it doesn't trap focus. Suppressing the overlay has no accessibility regression.

### WCAG Compliance
The brief "Connecting..." flash on active windows must maintain sufficient color contrast (`vars.color.textSecondary` on `vars.color.background`). This is unchanged by the fix. No WCAG issues introduced.

## Error States

### "Connecting..." vs "Failed" Distinction
If a session fails to connect (5+ attempts), `connectionStatus` becomes "failed" and `TerminalOutput` renders its own hard-fail banner with a Retry button. This is separate from `ConnectingPlaceholder`. When a session is "failed", `ConnectingPlaceholder` currently shows "Connecting {title}..." (because `failed !== "connected"`). This is a minor UX inconsistency — the placeholder text says "Connecting" for failed sessions. This is pre-existing and out of scope for this fix, but the plan should note it.

### Network Interruption UX
When a terminal reconnects after a network interruption (reconnect attempt 1-4 of 5), the overlay should briefly reappear on the ACTIVE window. Because `TerminalOutput` correctly sets `connectionStatus` based on `connectionAttempts`, this happens automatically. The fix should not break this.

## Recommended UX Behavior (for plan.md)
1. Active window: show overlay for cold sessions (brief flash, disappears on first output frame)
2. Inactive windows: suppress overlay entirely; show nothing (let the last DOM state stand)
3. On window activation: overlay appears if the terminal hasn't connected yet, disappears normally
4. Failed state: existing hard-fail banner in `TerminalOutput` handles this; `ConnectingPlaceholder` can filter out `failed` sessions (optional improvement, out of scope)
