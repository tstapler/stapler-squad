# Requirements: e2e-window-switcher-next-failures

## Item Summary

Five Playwright spec files fail exclusively on the CI Next build at commit `961107063`
(CI runs: [40815236216](https://github.com/tstapler/stapler-squad/actions/runs/40815236216),
[40818033842](https://github.com/tstapler/stapler-squad/actions/runs/40818033842),
[40818036314](https://github.com/tstapler/stapler-squad/actions/runs/40818036314)).
The failures were found during a Next-baseline re-record and are not listed in
`tests/e2e/baseline/baseline-fail-triage.json`, so they fall in no triage category.

## Failing Specs and Observed Errors

| Spec | Failing rows | First error (run 1) |
|---|---|---|
| window-switch-a11y.spec.ts | 24 | `getByRole('tablist', { name: 'Window switcher' }).getByRole('textbox')` not visible |
| a11y-responsiveness-states.spec.ts | 2 | axeSweep with 3 retained windows: violations list not equal to expected |
| window-keepalive.spec.ts | 2 | window-panel pane-leaf-* locator count mismatch |
| multi-window-cross-tab.spec.ts | 2 | fill timeout on the Window switcher tablist textbox |
| jump-to-session.spec.ts | 1 | click timeout waiting for `jump-to-session-role-item-work` |

The item notes: "Most share the Window switcher tablist textbox locator, so one root cause
(rename textbox not rendering, or a selector change) is plausible. INFERRED, not root-caused."

## Goals

1. Root-cause each failure cluster (textbox visibility, axe violations, pane-leaf mismatch, role-picker timeout).
2. Add triage entries to `tests/e2e/baseline/baseline-fail-triage.json` for every spec.
3. Fix the underlying code/test defects (or confirm they are already fixed).
4. Ensure all 5 specs pass on the current build (the Next build no longer exists as of PR #1385).

## Acceptance Criteria

1. Root cause of the rename textbox not visible failure is documented and confirmed (not just inferred).
2. Root cause of the axeSweep violations (a11y-responsiveness-states) is documented and confirmed.
3. Root cause of the pane-leaf count mismatch (window-keepalive) is documented and confirmed.
4. Root cause of the jump-to-session role-picker click timeout is documented and confirmed.
5. All 5 spec files pass on the Bun build (the only remaining build after PR #1385).
6. `tests/e2e/baseline/baseline-fail-triage.json` is updated with triage entries covering all failing rows.
7. No new baseline-fail rows are introduced by any fix.

The backlog item's criteria are authoritative where they differ from this list. Research contradicts the
explanations written into backlog criteria 2-4 (see research.md), so those need an owner decision.

Complexity: 1

## Out of Scope

- Fixing failures that are unrelated to the window-switcher / jump-to-session cluster.
- Re-recording the full Next baseline (that is already obsolete per PR #1385).
- Performance tuning or unrelated accessibility improvements.
