# Validation: e2e-window-switcher-next-failures

## Revision (implementation)

Checks for the revised plan: `WindowTabStrip` Jest tests; the five item specs on `chromium` and `chromium-dom`
with `--repeat-each=2`; the window tab strip cases in `accessibility.spec.ts`.

Results for step 5 and the whole set (local, `go build` binary via `TEST_SERVER_BINARY`):
five specs, chromium and chromium-dom, `--repeat-each=3 --retries=0`: 144 passed.

## Backlog criteria

| # | Check | Result |
|---|---|---|
| 1 | Guard in `page.tsx` `handleWindowSwitchCommitted` (`60a59ec20`, #1413); window-switch-a11y and multi-window-cross-tab pass | Met |
| 2 | Original job logs: same `nested-interactive` on Next and Bun | Not met as worded |
| 3 | Original job logs: same failure on Bun; click landed in the pane body | Not met as worded |
| 4 | Original job logs: menu item outside the viewport, on Next and Bun | Not met as worded |
| 5 | E2E full on the pushed head: no `unexpected` result in the five specs | Met (run 52165264167) |
| 6 | Triage entry `window-switcher-and-jump-to-session` | Met |
| 7 | Both ReducedMotion tests `expected` in all three runs | Met |

Readiness gate: PASS for the code and test work; criteria 2-4 are about explanations, not behaviour.
