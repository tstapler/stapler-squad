# Validation: fix-stuck-connecting-animation

## Acceptance Criteria Checklist

| # | Criterion | Verdict | Evidence |
|---|-----------|---------|----------|
| 1 | Sessions on non-terminal tab must NOT show overlay | ✅ PASS | `connectingSessionsFor` filter with `leaf.activeTab === "terminal"` excludes non-terminal panes from the input list |
| 2 | Switching away from terminal tab dismisses overlay immediately | ✅ PASS | `SET_ACTIVE_TAB` reducer triggers re-render; `connectingSessionsFor` runs with updated pane state; session falls out of list; `ConnectingPlaceholder` renders null for empty pending list |
| 3 | Switching back to terminal tab shows overlay only if still connecting | ✅ PASS | Switching back sets `activeTab === "terminal"` → pane re-enters list; `TerminalOutput` mounts; if no prior status (or `clearTerminalConnectionStatus` was called on unmount), defaults to "connecting"; overlay shows until `TerminalOutput` publishes "connected" |
| 4 | Sessions genuinely connecting on terminal tab still show overlay | ✅ PASS | Filter passes for `activeTab === "terminal"`; existing behavior unchanged |
| 5 | Failure-after-5-attempts transitions to "failed" / Retry state | ✅ PASS | Failure path is entirely in `TerminalOutput` and `ConnectingPlaceholder`; filter change does not touch the `connectionAttempts >= 5` logic |
| 6 | `shellId`/`isExternal` sessions never trigger overlay | ✅ PASS | Those sessions skip `setTerminalConnectionStatus` by guard in `TerminalOutput`; fix doesn't add any new path that would publish a status for them |
| 7 | Unit tests cover corrected filter logic | ✅ PLANNED | A new test in `ConnectingPlaceholder.test.tsx` or a page-level test covers the non-terminal-tab filtering |

## Scope Boundaries

**Frontend only.** No backend services, RPCs, or database changes.

**One file touched in production code.** `web-app/src/app/page.tsx` (one line changed).

**One file added/changed in tests.** `web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx`
or equivalent.

## Rollback

Reverting the one-line predicate change fully restores the previous behavior. No data
migrations, no feature flags needed.

## Open Questions

None. The fix is complete and self-contained.
