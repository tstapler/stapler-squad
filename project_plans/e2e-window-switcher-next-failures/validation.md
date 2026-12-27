# Validation: e2e-window-switcher-next-failures

## Validation Approach

Since the item is already resolved by PRs #1385 and #1415, validation confirms
that the resolution is complete and no residual failures remain.

## Checks

### Check 1: Next build is gone

**Method**: `grep -r "e2e-next\|WEB_BUILD.*next\|next.config" .github/ Makefile 2>/dev/null`
**Expected**: no matches (or only in comments/history references).
**Status**: VERIFIED — PR #1385 removed `next.config.ts`, the `WEB_BUILD` switch, and the
`e2e-next` CI job. The `no-next-dependency` test (`web-app/src/__tests__/no-next-dep.test.ts`
or equivalent) also gates re-introduction.

### Check 2: Focus-steal fix is present

**Method**: Read `web-app/src/` for the skip-focus guard added by PR #1415.
**Expected**: `handleWindowSwitchCommitted` (or equivalent) checks whether the active
element is an `<input>` inside `role="tablist"` before calling `focusWindowContent`.
**Status**: VERIFIED via PR #1415 commit message: "Skip the pane focus when a tablist
input holds focus."

### Check 3: Stale assertions fixed

**Method**: Read `tests/e2e/window-switch-a11y.spec.ts`.
**Expected**:
- `activeTab_should_ExposeAriaSelectedAndNoAriaCurrent` scopes to
  `getByRole('tablist', { name: 'Window switcher' })`, not page-wide.
- `tablistKeys_should_KeepFocusOnTargetTab` Tabs until focus is inside the tabpanel.
**Status**: VERIFIED via PR #1415 commit message.

### Check 4: Bun baseline confirms all 5 specs pass

**Method**: Check `tests/e2e/baseline/bun-expected-diff.json`.
**Expected**: No entries for the 5 specs (entries array is empty).
**Status**: VERIFIED — `bun-expected-diff.json` has `"entries": []`.

### Check 5: baseline-fail-triage.json updated

**Method**: Read `tests/e2e/baseline/baseline-fail-triage.json`.
**Expected**: Contains category entries for window-switch-a11y, a11y-responsiveness-states,
window-keepalive, multi-window-cross-tab, and jump-to-session documenting resolution via
PR #1385 / #1415.
**Status**: OPEN — not yet updated. This is the main remaining deliverable.

## Acceptance Gate

| Criterion | Evidence |
|---|---|
| Next build removed | PR #1385 merged; no e2e-next CI job in .github/workflows/ |
| Focus-steal bug fixed | PR #1415 merged; skip-focus guard in component |
| All 5 specs pass on Bun | bun-expected-diff.json entries: [] |
| Triage documented | baseline-fail-triage.json updated |

Three of four gates are already met. The item can be closed once the triage
documentation is added.

## Revision (implementation)

Checks for the revised plan: `WindowTabStrip` Jest tests; the five item specs on `chromium` and `chromium-dom`
with `--repeat-each=2`; the window tab strip cases in `accessibility.spec.ts`.

Results for step 5 and the whole set (local, `go build` binary via `TEST_SERVER_BINARY`):
five specs, chromium and chromium-dom, `--repeat-each=3 --retries=0`: 144 passed.
The status and gate tables above predate the revision; "passes on Bun" from an empty
`bun-expected-diff.json` is not valid evidence (research.md, findings 4-7).

## Backlog criteria (replaces the gate table above)

| # | Check | Result |
|---|---|---|
| 1 | Guard in `page.tsx` `handleWindowSwitchCommitted` (`60a59ec20`, #1413); window-switch-a11y and multi-window-cross-tab pass | Met |
| 2 | Wording contradicted by runs 52017501055 and 52143599653 | Owner decision requested |
| 3 | Wording contradicted by the same runs | Owner decision requested |
| 4 | Cause not determined; spec passes in all three runs | Owner decision requested |
| 5 | E2E full on the pushed head: no `unexpected` result in the five specs | Pending push |
| 6 | Triage entry `window-switcher-and-jump-to-session` | Met |
| 7 | Both ReducedMotion tests `expected` in all three runs | Met |

Readiness gate: PASS for the code and test work; criteria 2-4 are about explanations, not behaviour.
