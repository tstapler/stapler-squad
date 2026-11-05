# Plan: e2e-window-switcher-next-failures

## Disposition

This item is **already resolved** by two PRs that landed after the baseline capture:

- **PR #1385** (`c10cb7ebb`, Nov 1 2026): Removed Next.js and the CI Next build entirely.
- **PR #1415** (`0e10b865c`, Nov 2 2026): Fixed the focus-steal bug (root cause of 26 of
  the 31 failing rows) and two stale assertions in window-switch-a11y.

The remaining 5 failing rows (a11y-responsiveness-states: 2, window-keepalive: 2,
jump-to-session: 1) are confirmed as Bun-passing (bun-expected-diff.json entries: []).
They were timing-dependent failures specific to the Next SSR render path and are moot
now that the Next build is gone.

## Remaining Work

### Task 1: Add triage entries to baseline-fail-triage.json

`tests/e2e/baseline/baseline-fail-triage.json` does not contain entries for any of the 5
failing specs. Add a new category entry documenting:

- Spec files and row counts.
- Root causes (focus-steal bug, Next SSR timing, stale assertions).
- Resolution PRs (#1385, #1415).
- Status: resolved / no action required.

This is a documentation/housekeeping task; it does not change any source code.

**File**: `tests/e2e/baseline/baseline-fail-triage.json`
**Estimate**: 30 min

### Task 2: Verify all 5 specs pass on current Bun CI

Trigger a CI run (or check the most recent one) to confirm window-switch-a11y,
a11y-responsiveness-states, window-keepalive, multi-window-cross-tab, and
jump-to-session all show class=pass or class=flaky (not fail) on the Bun Chromium
project.

**Estimate**: 15 min (CI check only)

### Task 3 (optional): Confirm window-switch-a11y ReducedMotion tests now pass

PR #1415's commit message notes two ReducedMotion tests were still failing when the
PR was merged ("a scrollbar-color transition on the selected tab is running; not yet
explained"). Check whether those have since been fixed or should be added to the
baseline-fail-triage.

**File**: `tests/e2e/window-switch-a11y.spec.ts` (ReducedMotion describe block)
**Estimate**: 20 min

## Implementation Order

1. Task 2 — confirm current CI pass (non-blocking evidence).
2. Task 1 — write triage entries (can proceed concurrently with Task 2).
3. Task 3 — optional follow-up.

## What NOT to Do

- Do not re-record the Next baseline — that file (`next-e2e-baseline.json`) is an
  artifact of the removed Next build and will not be used again.
- Do not change `WindowTabStrip.tsx` to move the editor outside `role="tablist"` as
  part of this item (that is a separate a11y improvement, not required to close this).
- Do not add the 5 spec files to `build-coupled-specs.json` — they are not build-coupled;
  the failures were timing-specific to the Next SSR path.

## Adversarial Review

**Risk**: The ReducedMotion tests may still fail on Bun, adding new baseline-fail rows.
**Mitigation**: Task 3 checks this before merging any PR; if they fail, add them to the
triage document rather than leaving them untriaged.

**Risk**: jump-to-session's one `fail` and one `flaky` row could resurface on Bun if
the route-interception timing is marginal.
**Mitigation**: The bun-expected-diff.json is empty for this spec, and local Bun runs
passed at the time of capture. If a CI re-run shows this spec as `flaky`, the fix is a
`waitFor` guard on the route interception completing before clicking the menu trigger.
