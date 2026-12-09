# Validation: Fix Stuck "Connecting..." Animation

## Plan Completeness Check

| Requirement | Covered by | Verdict |
|---|---|---|
| Active/Stopped/Crashed sessions must not show "Connecting..." | Task 1 (fallback) + Task 3 (status gate) | ✅ |
| Disconnect before scrollback clears the state | Task 2 | ✅ |
| Unmounted sessions do not default to "connecting" | Task 1 | ✅ |
| Genuine connecting animation is preserved for new sessions | Task 2 adversarial review (stream doesn't disconnect before first output for new sessions) | ✅ |
| No new always-loading spinners | Task 4 timeout is a maximum bound, not a new spinner | ✅ |

## Risk Assessment

| Risk | Likelihood | Mitigation |
|---|---|---|
| Task 1 fallback change breaks an unconsidered consumer | Low — only `ConnectingPlaceholder` reads output | Search for all `useTerminalConnectionStatuses` call sites before shipping |
| Task 2 guard removal hides a spinner too early for genuinely slow connections | Low — disconnect = not connecting | 10s timeout in Task 4 provides a backstop for edge cases |
| Task 3 session-status check adds latency if session object not in scope | None — session list data is already in scope in `page.tsx:246` | No additional fetch needed |
| Timeout in Task 4 is too short for very slow cold starts | Low — 10s is generous; `SESSION_STATUS_CREATING` sessions would receive bytes before 10s | Make timeout configurable via feature flag if needed |

## Verification Plan

### Manual
1. Load session list with 5+ sessions including stopped/crashed ones — verify none show "Connecting..." after 2s.
2. Create a brand-new session — verify "Connecting..." shows during startup and disappears once terminal output arrives.
3. Navigate away from a session detail view and back — verify no stuck spinner on return.

### Automated
- Unit tests (Task 5) cover the three code-change points.
- Existing E2E session-lifecycle tests should not regress (they verify session detail view loads correctly).

## Confidence
High. All three root causes are confirmed with line-number evidence. The changes
are small and isolated to the frontend. No backend changes required.
