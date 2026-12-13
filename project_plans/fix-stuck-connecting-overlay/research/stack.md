# Stack Research: fix-stuck-connecting-overlay

## Technology Layers Involved

### React + TypeScript
- React 18's `useSyncExternalStore` powers `useTerminalConnectionStatuses` in `terminalConnectionStatus.ts` — the hook subscribes to a global Map of `sessionId → {status, retry}` entries.
- `useState` manages `isWaitingForStableSize` and `isLoadingInitialContent` inside `TerminalOutput`.
- The `windowActive` prop (boolean) is threaded into `TerminalOutput` but currently not used to suppress the overlay.

### xterm.js (pooled)
- xterm.js terminals are pooled; a "warm" entry (`warmRef.current = true`) skips the loading state entirely on remount.
- Pool entry temperature determines initial `isLoadingInitialContent` value: `useState(() => !warmRef.current)`.
- The terminal's `onResize` callback drives `useTerminalSizing.ts`'s `onTerminalResized`, which triggers connection after size stabilizes.

### ResizeObserver + DOM Visibility
- `useTerminalSizing.ts` relies entirely on `ResizeObserver` callbacks for size-stability detection; there is no polling fallback.
- Background keep-alive windows receive `hidden` and `inert` attributes; browsers (Chrome, Safari, Firefox) differ on whether `ResizeObserver` fires for `hidden` elements.
- Chrome: `ResizeObserver` does NOT fire zero-size events for `display:none` or `hidden` elements — the observer just goes silent, so `setIsWaitingForStableSize(false)` is never called.
- Cached dimensions (`getCachedDimensions(sessionId)`) can bypass the stability wait IF `containerWidth > 0` at mount (line ~268 of `useTerminalSizing.ts`), but hidden panes report `containerWidth = 0`, so this fast-path is also blocked.

### vanilla-extract CSS
- `ConnectingPlaceholder.css.ts` applies `position: absolute; inset: 0; background: vars.color.background` — a full-pane opaque cover using the design token system.
- No CSS-level guard for active vs. inactive windows.

### ConnectRPC Streaming
- Terminal connections are established over ConnectRPC streaming; the connection is not attempted until `connect(cols, rows)` is called from `useTerminalSizing.ts` after size stability.

## Current Versions (from package.json)
- React: 18.x
- xterm.js: used via `@xterm/xterm`; version pinned in `web-app/package.json`
- vanilla-extract: `@vanilla-extract/css`
- TypeScript: 5.x

## Dependencies Required for Fix
No new dependencies are needed. The fix is entirely in existing React state management, the global `terminalConnectionStatus` store, and conditional rendering logic.

## Key Constraint
`useSyncExternalStore` with a module-level `Map` is the established pattern for this store; any fix should follow the same pattern rather than introducing a Context provider, which would require threading through `WindowKeepAliveHost` and `WindowsProvider`.
