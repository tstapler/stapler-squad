# Triage: Terminal pane — hard failure before first connect shows no Retry alert

## Bug summary

`TerminalOutput.tsx` line ~2346 gates the hard-fail alert behind
`showReconnectBanner && isHardFailed`. `showReconnectBanner` is set by a timer
that only arms when `hasEverConnectedRef.current === true` (line ~1358), so it
stays `false` for the entire lifetime of a pane that never connects once.
Any non-retriable close code (WS 4004 session-not-found, `Code.NotFound`,
`Code.Unauthenticated`, `Code.FailedPrecondition`, `HUB_START_FAILED`) received
before the first successful connect renders nothing — blank pane, no alert, no
Retry button. The toolbar `" • Terminal unavailable"` text fires on `isHardFailed`
alone and is therefore unaffected.

## Files

- `web-app/src/components/sessions/TerminalOutput.tsx` — render condition change
- `web-app/src/components/sessions/__tests__/TerminalOutput.reconnect.test.tsx` — new tests

## Fix

Change the hard-fail banner condition from `showReconnectBanner && isHardFailed`
to `isHardFailed` alone. The worktree-missing path and the generic path inside
the banner are unchanged.

## Acceptance criteria

1. `grep -n "showReconnectBanner && isHardFailed" web-app/src/components/sessions/TerminalOutput.tsx`
   returns no matches.

2. `TerminalOutput.reconnect.test.tsx` contains a test that simulates WS close
   code 4004 (session not found) before the first connect event and asserts that
   an element with `role="alert"` is present in the rendered output.
   `cd web-app && bunx jest --testPathPatterns="TerminalOutput.reconnect" --no-coverage`
   passes with that test counted in PASS.

3. `TerminalOutput.reconnect.test.tsx` contains a test that simulates
   `Code.FailedPrecondition` (worktree missing) before the first connect event
   and asserts the "Retry now" button is present.
   `cd web-app && bunx jest --testPathPatterns="TerminalOutput.reconnect" --no-coverage`
   passes with that test counted in PASS.

4. The toolbar indicator regression guard passes: `grep -n "isHardFailed && (" web-app/src/components/sessions/TerminalOutput.tsx`
   still returns the existing toolbar line (~2056) unchanged, confirming the
   toolbar path was not modified.
