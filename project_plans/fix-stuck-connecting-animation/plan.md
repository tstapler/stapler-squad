# Plan: Fix Stuck "Connecting..." Animation

## Strategy
Fix all three root causes independently. Each is a small, targeted change. Order
by impact: RC-1 alone fixes the majority of stuck sessions visible in the screenshot.

---

## Task 1 — Replace the `"connecting"` fallback with `"unknown"` (RC-1)

**File:** `web-app/src/lib/terminal/terminalConnectionStatus.ts:45`

Change:
```ts
return sessionIds.map((id) => entries.get(id)?.status ?? "connecting");
```
To:
```ts
return sessionIds.map((id) => entries.get(id)?.status ?? "unknown");
```

Add `"unknown"` to the `TerminalConnectionStatus` union type (wherever defined).

**In `ConnectingPlaceholder.tsx`**: update the condition that filters sessions to
show the overlay — only show it for `"connecting"` status, not `"unknown"`. An
`"unknown"` session that has never had a terminal mounted does not need a
connecting overlay; it simply hasn't been visited.

This eliminates the "Connecting..." label for every session the user has not
actively opened in this page lifecycle.

---

## Task 2 — Clear `isLoadingInitialContent` on clean disconnect before scrollback (RC-2)

**File:** `web-app/src/components/sessions/TerminalOutput.tsx:1311–1316`

The existing disconnect handler:
```ts
// only clears if isInitialScrollbackDoneRef.current
if (wasConnected && !isConnected && isInitialScrollbackDoneRef.current) {
  setIsLoadingInitialContent(false);
}
```

Change to always clear on disconnect (whether or not scrollback completed):
```ts
if (wasConnected && !isConnected) {
  setIsLoadingInitialContent(false);
}
```

Rationale: if the stream disconnected cleanly we either got content (normal) or
didn't (session was empty/stopped). Either way "connecting" is no longer accurate.
The five-failure path (L1372) already handles repeated reconnection failures.

---

## Task 3 — Use backend session status to gate `ConnectingPlaceholder` (RC-1 defense-in-depth)

**File:** `web-app/src/components/window/ConnectingPlaceholder.tsx`

For sessions whose backend status is `SESSION_STATUS_STOPPED`,
`SESSION_STATUS_CRASHED`, or `SESSION_STATUS_PERMANENTLY_FAILED`, never show the
"Connecting..." overlay regardless of the terminal connection status map. These
sessions are definitively not connecting.

This requires passing the session object (already available from the session list)
into the `connectingSessionsFor` filter and checking `session.status`.

---

## Task 4 — Timeout fallback for `isLoadingInitialContent` (RC-2/RC-3 defense-in-depth)

**File:** `web-app/src/components/sessions/TerminalOutput.tsx`

Add a `useEffect` with a timeout (e.g. 10 seconds) that sets
`isLoadingInitialContent(false)` if it hasn't cleared by then. This is the last-
resort safety net for any path that doesn't clear the flag explicitly.

```ts
useEffect(() => {
  if (!isLoadingInitialContent) return;
  const id = setTimeout(() => setIsLoadingInitialContent(false), 10_000);
  return () => clearTimeout(id);
}, [isLoadingInitialContent]);
```

---

## Task 5 — Tests

1. Unit test for `terminalConnectionStatus.ts`: verify an unmapped session ID
   returns `"unknown"` (not `"connecting"`) after the Task 1 change.
2. Unit test for `ConnectingPlaceholder`: verify sessions with status `STOPPED`/
   `CRASHED` are excluded from the connecting list regardless of terminal status map.
3. Unit test for `TerminalOutput` (or `useTerminalStream` hook): simulate a clean
   disconnect before first output — verify `connectionStatus` eventually transitions
   to something other than `"connecting"`.

---

## Implementation Order
1. Task 1 (highest impact, lowest risk — changes only the default value)
2. Task 2 (medium — removes an existing guard; needs test to prove correctness)
3. Task 3 (defense-in-depth — additional session-status check)
4. Task 4 (last-resort timeout — lowest priority)
5. Task 5 (tests throughout)

---

## Adversarial Review

**Q: Could changing the fallback from `"connecting"` to `"unknown"` break anything?**
A: The only consumer is `ConnectingPlaceholder.tsx`'s filter. After Task 1,
`"unknown"` entries are excluded from the overlay. No other code depends on the
fallback value (confirmed by search — `useTerminalConnectionStatuses` output is
only consumed by the placeholder filter). Low risk.

**Q: Does removing the `isInitialScrollbackDoneRef` guard in Task 2 cause
regressions where the placeholder hides prematurely?**
A: The placeholder shows "Connecting" to signal "we haven't gotten content yet".
Once the WebSocket disconnects cleanly, we're in one of two states: (a) we got
content (placeholder was already gone), or (b) we got nothing (the session is
empty/stopped — continuing to show "Connecting" is wrong). Removing the guard
makes case (b) correct. The genuine-connecting animation for new sessions
(Task 4 requirement) is unaffected because new sessions don't disconnect before
their first output — they transition through `SESSION_STATUS_CREATING` to `ACTIVE`
while the pane starts.

**Q: What about pool eviction (RC-3)?**
A: The timeout in Task 4 covers this. If eviction + reconnect lands with no bytes
within 10 seconds, the spinner hides. Task 3 (status-based gate) provides a
structural guard for stopped/crashed sessions regardless of pool state.
