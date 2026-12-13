# Research: Fix Stuck "Connecting..." Animation

## Key Files

| File | Role |
|---|---|
| `web-app/src/components/window/ConnectingPlaceholder.tsx:46` | Renders "Connecting {title}..." overlay for every session whose status ≠ "connected" |
| `web-app/src/lib/terminal/terminalConnectionStatus.ts:45` | Module-level `Map<sessionId, {status, retry}>` — **fallback is `"connecting"`** |
| `web-app/src/components/sessions/TerminalOutput.tsx:895–899` | Computes `connectionStatus` from `connectionAttempts` + `isLoadingInitialContent` |
| `web-app/src/components/sessions/TerminalOutput.tsx:178` | `isLoadingInitialContent` starts as `!warmRef.current` (true for cold pool entries) |
| `web-app/src/components/sessions/TerminalOutput.tsx:1311–1316` | Disconnect path — only clears `isLoadingInitialContent` if `isInitialScrollbackDoneRef.current` |

## Root Causes (Confirmed)

### RC-1: "connecting" fallback for sessions with no status entry
`terminalConnectionStatus.ts:45`:
```ts
return sessionIds.map((id) => entries.get(id)?.status ?? "connecting");
```
Any session that has never had a `TerminalOutput` mounted — common because the
keep-alive layout may enumerate sessions that the user has not visited — returns
`"connecting"` permanently. This is the most common cause of the bug in the
screenshot (many sessions stuck).

### RC-2: `isLoadingInitialContent` not cleared on clean disconnect before scrollback
`TerminalOutput.tsx:1311–1316`: when the WebSocket stream disconnects cleanly
before `isInitialScrollbackDoneRef.current` is set, the flag remains `true`.
The comment at L836 acknowledges a prior fix for stream *errors* but the
clean-disconnect path is unprotected. Result: session stays at "connecting"
indefinitely.

### RC-3: Pool eviction resets warm state
When the WebSocket pool evicts a session entry and it re-mounts, `warmRef.current`
resets to `false`, so `isLoadingInitialContent` starts `true` again. If the
reconnection stream receives no terminal bytes (e.g. stopped session), it stays
stuck.

## Proto Status Values (Backend)
`SESSION_STATUS_ACTIVE=1`, `SESSION_STATUS_PAUSED=4`, `SESSION_STATUS_CREATING=6`,
`SESSION_STATUS_STOPPED=7`, `SESSION_STATUS_HIBERNATED=8`,
`SESSION_STATUS_RESTORING=9`, `SESSION_STATUS_CRASHED=10`,
`SESSION_STATUS_PERMANENTLY_FAILED=11`.

There is no "Connecting" in the backend enum. The backend never sends a
"connecting" event over the terminal stream.

## `isLoadingInitialContent` clearing paths
Cleared only by:
1. First terminal byte received (L601, `setOnFirstOutput` callback)
2. Scrollback write completes (L730)
3. Stream error (L840 — explicit prior fix)
4. Disconnect *after* prior first-output (L1315, guarded by `isInitialScrollbackDoneRef.current`)
5. Five failed connection attempts (L1372)

Path 4 is the gap: disconnect *without* prior first-output leaves the flag set.

## Related: `TerminalOutput` in `TerminalOutput.tsx:2028`
Separate "Connecting..." label in the terminal's own toolbar — driven by
`terminalState === "CONNECTING" || terminalState === "LOADING"`. Secondary issue;
same underlying cause (WebSocket hasn't established yet or no bytes received).
