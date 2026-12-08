# CDP Chrome-wait: bounded, visible, retryable

Source: backlog item 146ed8ae-87a0-47c9-8778-1bafcf04eccf. `session/cdp/manager.go` `runLoop` re-enters
"Chrome not detected within timeout" forever, logging a Warn every cycle.

## Requirements
1. **Bounded wait.** Chrome-detect polling gives up after a max attempt count, with exponential backoff
   between attempts, then moves to terminal `CDPStatusUnavailable` (port retained) and the loop exits.
2. **Retry.** `CDPStreamManager.Retry()` restarts the loop from a terminal/unavailable state; exposed as
   `POST /api/sessions/{id}/cdp-retry`; BrowserTab shows an unavailable message plus a Retry button when
   a port is allocated.
3. **Log once per state change.** The Warn is emitted on the first entry into NoBrowser and on the
   terminal give-up, not once per timeout.

## Out of scope
No proto change (state enum already has UNAVAILABLE); no change to screencast reconnect logic.

## Verification
Go unit tests on runLoop give-up/retry/log counts (injectable timings); handler test; jest test for Retry button.
