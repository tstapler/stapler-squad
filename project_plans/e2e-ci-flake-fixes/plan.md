> **Superseded.** This plans a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Implementation Plan: e2e CI Flake Fixes

## Overview

Five root causes, six fix surfaces. Ordered by impact/risk (highest impact first),
with gate-failure-producing bugs before speculative CSS work.

---

## Tasks

### Task 1 — Fix comparator: N=1 flaky-class must produce `warn`, not `fail`

**File:** `scripts/e2e-baseline-compare.ts`, function `evaluateBaselineFlakySpec`

**Change:** Add a `MIN_RUNS_FOR_FLAKY_ESCALATION` guard before the gate-failure path:

```ts
// Current (wrong at N=1):
if (ratio >= FLAKY_CLASS_FAIL_THRESHOLD) {
  // ... returns severity: "fail"
}

// Fixed:
if (ratio >= FLAKY_CLASS_FAIL_THRESHOLD && n >= MIN_RUNS_FOR_FLAKY_ESCALATION) {
  // ... returns severity: "fail"
}
if (ratio >= FLAKY_CLASS_FAIL_THRESHOLD && n < MIN_RUNS_FOR_FLAKY_ESCALATION) {
  if (diffEntry) { ... return report severity ... }
  return { severity: "warn", ..., message: `baseline 'flaky' failed ${finalFailCount}/${n} Bun runs (single run, not enough to gate); dispositioned in triage.` };
}
```

This matches the symmetry already present in `evaluateBaselinePassSpec`, which
uses `MIN_RUNS_FOR_FLAKY_ESCALATION` before escalating retry-then-pass to a
gate failure.

**Estimate:** 1h

---

### Task 2 — Update comparator unit tests for N=1 flaky-class behavior

**File:** `tests/e2e/baseline/e2e-baseline-compare.test.ts`

**Changes:**

1. Update `FL1` ("a flaky-class test failing on Bun while Next is clean still fails
   the gate"): with N=1, the gate should now exit 0 with a `warn`, not exit 1.
   Change assertion: `expect(gate(HARD, PASS).exitCode).toBe(0)` and add
   `expect(gate(HARD, PASS).findings.some(f => f.severity === 'warn')).toBe(true)`.

2. Add `FL1b` (new): baseline-flaky spec that fails 2/3 Bun runs, Next clean →
   gate failure (the N>=2 / 2/3 threshold still fires). Use the fixture-based
   `run()` helper, mirroring the Z3 shape but with `nextReport` clean and
   `bunReports` having 2 fail + 1 pass.

3. Add `FL1c` (new): N=1, no control run, baseline-flaky spec that hard-fails →
   `warn`, exit 0. This is the actual CI shape (no `--next-report`), confirming
   the fix covers the production scenario.

**Estimate:** 1h (fixtures may require new JSON files; reuse existing f2-*/z3-*
shapes with minor edits)

---

### Task 3 — Fix leader-command-bar registration race in `gotoHome()`

**File:** `tests/e2e/leader-command-bar.spec.ts`

**Root cause:** `gotoHome()` waits for `body[data-command-bar-ready]` and
`role="tablist" name="Window switcher"`, but the Windows shortcut group's
`useEffect` (in `page.tsx`) may not have fired yet. The test then opens the
bar and asserts `count > 1` in the same frame the registration completes.

**Fix:** In `gotoHome()`, after pressing the LEADER key to open the bar, add a
`waitFor` that polls until `command-bar-item` count >= 2 (covering both Windows
and Notifications groups) before the calling test does anything further. The
bar open and the registration wait can be combined there since `gotoHome` does
not itself press the leader key — the fix belongs before the bar is opened, by
changing the bar-ready wait to also confirm at least one group registration has
landed:

```ts
async function gotoHome(page: Page): Promise<void> {
  await page.addInitScript((key) => localStorage.setItem(key, 'true'), ONBOARDED_KEY);
  await page.goto(`${BASE_URL}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('body[data-command-bar-ready="true"]');
  await expect(page.getByRole('tablist', { name: 'Window switcher' })).toBeVisible();
  // Wait for all shortcut groups (Windows + Notifications) to register.
  // Open the bar transiently, check count, then close before returning.
  await page.keyboard.press(LEADER);
  await expect(page.getByTestId('command-bar-item')).toHaveCount(2, { timeout: 3000 });
  // Note: individual tests re-open the bar themselves; close here before returning.
  await page.keyboard.press('Escape');
  // Wait for bar to close so subsequent LEADER press in the test starts clean.
  await expect(page.getByRole('dialog', { name: 'Command bar' })).not.toBeVisible({ timeout: 2000 });
}
```

The existing test `jk_should_moveAriaActiveDescendantThroughTheList` will then
see count >= 2 reliably.

**Estimate:** 1h

---

### Task 4 — Raise terminal-resync hard-fail banner timeout

**File:** `tests/e2e/terminal-resync-banner.spec.ts`

**Changes:**

1. Raise the `role="alert"` banner visibility timeout from 10000ms to 15000ms.
2. Raise the `role="tab"` visibility timeout in `openSessionDetailView` from
   8000ms to 12000ms, matching the terminal WebSocket wait already at 10s.
3. Optionally: add a `page.waitForFunction` poll on `connectionCount >= 2`
   before asserting the hard-fail banner, so the test does not race the stall
   watchdog + reconnect timer.

**Estimate:** 30min

---

### Task 5 — Investigate and fix repo-path-picker dropdown clipping at 390x844

**Files:** `web-app/src/` CSS/component files for `RepoPathInput` and the
Omnibar modal panel.

**Root cause (from research):** At 390x844 viewport with CI's headless
renderer, the `path-completion-dropdown` escapes the modal panel's bottom
boundary by ~42px. The modal's `max-height: 80vh` (= ~675px at 844px height)
sets the panel bottom at y≈759; the dropdown bottom lands at 801. The
`scrollIntoView({ block: 'nearest' })` within the geometry probe reveals the
overflow is real, not an artifact of the probe.

**Investigation steps (required before code change):**

1. Find the dropdown's CSS positioning: is it `position: absolute` without a
   `max-height` or `overflow: auto` relative to the modal panel?
2. Confirm whether the modal panel has `overflow: hidden` or `overflow: auto`.
3. Determine whether adding `overflow: hidden` to the modal panel clips the
   dropdown correctly without breaking the existing UX (the dropdown should
   scroll-into-view within the panel, not get clipped visually mid-dropdown).

**Fix options (in preference order):**

A. Add `max-height` clamping to the dropdown itself, computed relative to the
   modal panel's bottom, so it shrinks to fit rather than overflowing.
B. Apply `overflow: hidden` to the modal panel and ensure the dropdown uses
   `position: fixed` or its own scroll container.
C. If the fix is non-trivial or risky for other viewports, add T-E2E-RPP-007
   and T-E2E-RPP-008 to `bun-expected-diff.json` with a linked tracking issue
   as a temporary escape hatch (blocker: an issue URL is required by the
   comparator's `validateExpectedDiffEntries` check).

**Estimate:** 2h (investigation + fix) OR 30min (bun-expected-diff escape hatch)

---

### Task 6 — Confirm log-flood 5K is covered by comparator fix (no-op)

**File:** None.

After Task 1 lands, a single N=1 failure of the `5K lines/sec` test (baseline
class `flaky`) will produce a `warn`, not a `fail`. No change to the test or
baseline needed. Verify by confirming `next-e2e-baseline.json` has the correct
`flaky` classification for `terminal-stress/log-flood.spec.ts :: 5K lines/sec`.

**Estimate:** 15min (verification only)

---

### Task 7 — Backlog state isolation (deferred)

**Files:** `tests/e2e/backlog.spec.ts`, `tests/e2e/backlog-copy-link.spec.ts`

The root cause (shared server accumulates backlog state) is known and tracked
under the separate backlog-flows issue. These two specs are out of scope for
this item. If comparator fix (Task 1) causes them to surface as `warn` instead
of `fail`, no further action is needed here. If they remain `fail`-severity
after Tasks 1-5, add entries to `bun-expected-diff.json` referencing the
backlog-flows issue URL.

**Estimate:** 30min (add bun-expected-diff entries if still needed after Task 1)

---

## Implementation Order

1. Task 1 (comparator fix) — foundation; resolves log-flood and lowers noise
2. Task 2 (unit tests) — immediately follows Task 1; validates the logic change
3. Task 3 (leader-command-bar) — independent; test-only fix
4. Task 4 (terminal-resync timeout) — independent; test-only fix
5. Task 5 (repo-path-picker CSS) — most uncertain; depends on investigation
6. Task 6 (log-flood verification) — confirm after Task 1 merged
7. Task 7 (backlog deferred) — only if still needed after Task 1

Tasks 3 and 4 can be done in parallel with Task 2.

---

## Adversarial Review

### Risk 1: FL1 semantics change may mask real regressions

**Concern:** Changing FL1 from `fail` to `warn` at N=1 means a CI run that
catches a real `flaky → fail` regression in a single run will only warn, not
gate. The window between the first CI catch and the second is one CI cycle.

**Mitigation:** This matches the existing `pass`-class behavior: a single
retry-then-pass at N=1 is a `warn` for `pass`-class too. The design intent
(framed in the plan's Story 0.1) is that N=3 is the definitive test for
flaky-class escalation. N=1 is a quick sanity check; a one-off failure of a
known-flaky test is below the evidence threshold. The local 3-run procedure
still provides the N=3 gate before the expected-diff list is updated.

**Verdict:** Acceptable. Add a comment in `evaluateBaselineFlakySpec` explaining
the N=1 degenerate case explicitly, so future readers understand the intent.

### Risk 2: FL1b fixture may not cover the actual 2/3 threshold path

**Concern:** The existing `FL1` test drives the comparator via the `gate()`
inline helper (not file fixtures). `FL1b` as described uses `run()` with
fixtures, which spawns ts-node. This is slower and requires new fixture files.

**Mitigation:** `FL1b` can use the same inline `gate()` helper by constructing
N=2 bun reports directly — no new fixture files needed. Example:
```ts
test("FL1b: flaky-class failing 2/2 Bun runs with Next clean — gate failure", () => {
  const r = compare({ baseline, expectedDiff: { entries: [] }, nextReport: rep(PASS), bunReports: [rep(HARD), rep(HARD)] });
  expect(r.exitCode).toBe(1);
});
```

### Risk 3: gotoHome leader-open/close sequence breaks esc-cancel tests

**Concern:** `gotoHome()` now opens and closes the bar internally. The test
`esc_should_closeBarAndReturnFocusToPreviousElement` focuses a link before
calling `gotoHome()`, then checks that focus returns there after Escape. If
`gotoHome()` changes focus (by opening/closing the bar internally), the test
may break.

**Mitigation:** Reorder `gotoHome()` to: (a) navigate to page, (b) wait for
ready state + tablist, (c) wait for `command-bar-item` count to be >= 2 WITHOUT
opening the bar (using a poll on the internal registration counter if exposed,
or a `page.waitForFunction` on the commander store's group count).

Alternatively, expose a `data-command-bar-groups` attribute on the body element
(counting registered groups) set by the same `useEffect` chain, so the test can
await it without side-effecting the bar's visible state. This is cleaner than
the open/close workaround.

**Verdict:** The open/close approach is fragile. Prefer exposing a `data-` attribute
or a `waitForFunction` on an internal counter that does not require opening the bar.

### Risk 4: Terminal-resync timeout increase masks slow server startup

**Concern:** Raising timeouts from 10s to 15s means a genuinely slow test
(server not started, session not created) passes but takes 15s to report.

**Mitigation:** Acceptable; the CI step already has a 10-minute timeout. The
test is infrastructure-sensitive by design (uses real WS connections). Note
the increase in a comment.

### Risk 5: Repo-path-picker CSS fix may affect other viewports

**Concern:** Adding `overflow: hidden` to the modal or `max-height` to the
dropdown could clip content on larger viewports where the dropdown is expected
to extend below items.

**Mitigation:** The fix must be scoped to the 390x844 breakpoint or use a
`max-height: calc(100% - top)` formula that is visually a no-op on larger
viewports where the dropdown fits within the modal. T-E2E-RPP-001 through
T-E2E-RPP-006 (the passing tests) must remain passing after the change.

### Risk 6: `bun-expected-diff.json` escape-hatch requires an issue URL

The comparator's `validateExpectedDiffEntries` rejects entries without a valid
`https://` issue URL with a gate failure. Any new `bun-expected-diff.json`
entries for backlog-flows or repo-path-picker must reference a real issue URL
before they are committed.

---

## Acceptance Criteria Verification Map

| AC | Task(s) |
|---|---|
| AC-1: flaky N=1 → warn | Task 1 |
| AC-2: leader-command-bar race fixed | Task 3 |
| AC-3: terminal-resync timeout | Task 4 |
| AC-4: backlog shared state | Task 7 (or deferred) |
| AC-5: repo-path-picker CI geometry | Task 5 |
| AC-6: log-flood covered by comparator fix | Task 6 |
| AC-7: comparator unit test coverage | Task 2 |
| AC-8: CI green 3 consecutive runs | All tasks merged |
