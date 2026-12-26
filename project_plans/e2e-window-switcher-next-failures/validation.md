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
