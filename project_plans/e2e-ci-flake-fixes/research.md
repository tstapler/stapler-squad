> **Superseded.** This plans a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Research: e2e CI Flake Fixes

## 1. Comparator Logic at N=1

### Source: `scripts/e2e-baseline-compare.ts`

**Gate rule (lines 254-255):**
```ts
const FLAKY_CLASS_FAIL_THRESHOLD = 2 / 3;
const MIN_RUNS_FOR_FLAKY_ESCALATION = 2;
```

**Baseline-`pass` spec at N=1** (`evaluateBaselinePassSpec`):
- `failCount >= 1` → gate failure (correct: any hard failure is a regression)
- `flakyCount >= 1` and `n < MIN_RUNS_FOR_FLAKY_ESCALATION` → `warn` (not a gate failure — works correctly at N=1 since `n=1 < 2`)
- Retry-then-pass at N=1 produces a `warn`, not a `fail`. ✓ This is correct.

**Baseline-`flaky` spec at N=1** (`evaluateBaselineFlakySpec`):
- Uses `finalStatus(attempts)` per run, counts how many runs' final status is in `FAILED_STATUSES`.
- `ratio = finalFailCount / n`. At N=1: if final status is failed, ratio = 1/1 = 1.0 >= 2/3 → **gate failure**.
- This is the bug: a single N=1 run of a `flaky`-class test that ends in failure (even if it retried) hits the >= 2/3 threshold and gates.
- The `MIN_RUNS_FOR_FLAKY_ESCALATION` guard only applies to baseline-`pass` / persistent-flake escalation, NOT to the flaky-class path.

**Fix surface:** `evaluateBaselineFlakySpec` — the threshold logic must check `n >= MIN_RUNS_FOR_FLAKY_ESCALATION` before treating a single-run final-failure as a gate failure. At N=1 the result should be `warn`, not `fail`.

### Existing test coverage (gap identified)

`tests/e2e/baseline/e2e-baseline-compare.test.ts`:
- `Z3`: baseline-`flaky` failing 1/3 on Bun (N=3) → warn, exit 0. ✓
- `FL1`: baseline-`flaky` failing on Bun while Next is clean → gate fail (N=1 fixture, one report). This test asserts `exitCode === 1`.

**FL1 is the problem test**: it tests the N=1 / no-control-run / flaky-class case and currently expects a gate failure. The proposed fix would change this expectation. `FL1` must be updated to expect `warn` / exit 0 when N=1 and there is no control run. A new test `FL1b` should cover the multi-run (N>=2) threshold: 2/3 Bun runs failing a flaky-class spec should still gate.

---

## 2. Leader Command Bar Registration Race

### Source: `web-app/src/lib/window/useWindowShortcuts.ts` (lines 214-232)

The Windows group ("w" branch) is registered by a `useEffect` in `useWindowShortcuts`, called from **`page.tsx`**.

### Source: `web-app/src/components/command-bar/CommandBar.tsx` (lines 69-76)

`data-command-bar-ready="true"` is set by a `useEffect` in `CommandBar`, which is mounted in **`CockpitShell`** (layout level).

### Source: `web-app/src/components/layout/CockpitShell.tsx` (line 39)

`useNotificationShortcuts()` is called from `CockpitShell`, which registers the Notifications group ("n" branch) on mount.

### Mount order and the race

In Next.js App Router, the layout component (`CockpitShell`) renders before the page component (`page.tsx`). React fires effects bottom-up (children before parents) within a synchronous render, but Next.js may hydrate the layout and page as separate streams. In practice the test comment confirms: "The Windows group registers from the page's effects, which can land after the layout-level bar is ready."

Specifically:
1. `CommandBar`'s `useEffect` runs → sets `data-command-bar-ready="true"`.
2. Test's `gotoHome()` sees `body[data-command-bar-ready="true"]` and also waits for `role="tablist" name="Window switcher"` (the visual UI element).
3. BUT `useWindowShortcuts`'s `useEffect` (which registers `window.seq.1..9`, `window.seq.next`, etc. with `group: "Windows"`) may not have run yet.
4. When the test opens the leader bar and counts `command-bar-item` elements, it gets 1 (Notifications registered via layout) instead of >= 2.

**Root cause:** `gotoHome()` waits for the visual element (Window switcher tablist) but NOT for the shortcut registrations that populate the command bar items. The Window switcher tablist being visible does NOT guarantee `useWindowShortcuts`'s registration `useEffect` has fired.

**Fix:** `gotoHome()` should wait for `page.getByTestId('command-bar-item').count()` to reach >= 2 after pressing the LEADER key, OR the test should explicitly open the bar and retry until count >= 2. The simplest fix is to add a waitFor after pressing the leader that retries until `command-bar-item` count is >= 2 (up to a reasonable timeout, e.g. 3s), rather than asserting count immediately.

---

## 3. Terminal Resync Hard-Fail Timeout

### Source: `tests/e2e/terminal-resync-banner.spec.ts` (lines 204-261)

The `hardFailBanner_should_ShowRetryAndReattemptConnection_When_Clicked` test:
1. Routes WebSocket via `page.routeWebSocket(/StreamTerminal/)`.
2. Opens the session detail view — waits 8s for tab visibility.
3. Waits up to 8s for `activeWs` to be non-null (real WS connection).
4. Force-closes the WS with code 4004 (non-retriable: `NON_RETRIABLE_WS_CODES`).
5. **Waits up to 10s** for `role="alert"` containing a `button[name="Retry"]` to be visible.

**Timing budget analysis:**
- Steps 1-3 take 2-16s total (tab: up to 8s, WS: up to 8s, though usually much less).
- After `activeWs!.close()`, the client must detect the WS close → set `isHardFailed=true` → re-render with hard-fail banner.
- The 10s budget for the banner appearance should be more than sufficient in theory.

**Likely failure mode in CI:** The session `terminal-resync-banner-e2e-fixture` is created in `beforeAll`. On a shared CI runner, if the previous test suite left the server busy, the `openSessionDetailView` function may be slow. The `beforeAll`'s `createSession` call could also race with other tests. The 8s timeout for `role="tab"` visibility and `activeWs` could both be close to the edge under CPU pressure.

Additionally, the locator `page.getByRole('alert').filter({ has: page.getByRole('button', { name: 'Retry' }) })` requires the Next.js route announcer (also `role="alert"`) not to match — which should work since the filter narrows it. The 10s wait after `close()` is generous unless the WS close event is delayed by the browser's internal queue under CPU starvation.

**Recommended fix:** Increase the `await expect(hardFailBanner).toBeVisible({ timeout: 10000 })` to 15000ms and the tab wait from 8000ms to 12000ms. This is a low-risk timeout increase. Alternatively, use `page.waitForEvent('response')` or another concrete signal rather than waiting on the banner's appearance directly.

---

## 4. Repo Path Picker T-E2E-RPP-007/008 CI Geometry Failure

### Source: `tests/e2e/repo-path-picker-parity.spec.ts` (lines 234-259, 301-324)

T-E2E-RPP-007/008 use `page.setViewportSize({ width: 390, height: 844 })` inside the test and then measure `dropdown.bottom <= modal.bottom`. The failure: `dropdown bottom 801 > modal bottom 759`.

### Project: `chromium` (not `mobile-chromium`)

The `repo-path-picker-parity.spec.ts` file is NOT in `MOBILE_SPECS`, so it runs under the `chromium` project using `Desktop Chrome` (1600x900 default) with the viewport overridden mid-test via `page.setViewportSize()`.

The `chromium` project enables `--use-gl=swiftshader` and `--disable-gpu-sandbox` in CI for headless rendering. Local runs do not use these flags.

### Root cause hypothesis

Font rendering differences between local Chromium and CI's headless SwiftShader-enabled Chromium cause slightly different computed element heights. With more sessions in the shared server accumulating throughout the test run, the modal panel may also be taller (more history rows = more scrollable content = different panel geometry). The `scrollIntoView({ block: 'nearest' })` call within `readDropdownGeometry` only scrolls the dropdown into the viewport; if the modal panel's computed height is affected by the number of rows it contains AND the font height differs by 1px, the bottom values could diverge.

**Specific numbers:** dropdown bottom 801 vs modal bottom 759. This is a 42px gap — far larger than a 1px font difference. This suggests the dropdown is overflowing the modal panel significantly in CI. The modal's `max-height: 80vh` at 390x844 = 675px. The modal bottom of 759 implies the top of the modal is at y=84 (759-675). A dropdown bottom of 801 means the dropdown extends 42px below the modal's bottom edge.

This is a real CSS/layout bug that's reproducible at 390x844 under headless CI conditions. It passes locally either because local Chromium renders slightly different computed heights OR because the shared server has fewer history entries during local runs (fewer sessions = fewer dropdown rows = smaller dropdown).

**Fix approach:** Investigate the CSS overflow behavior of the RepoPathInput dropdown at 390x844 under CI conditions. The dropdown needs `overflow: hidden` or `max-height` clamping relative to its containing modal panel.

---

## 5. Backlog Shared-Server State

Covered by a separate backlog-flows tracking issue. The affected specs:
- `backlog.spec.ts` (clear filters, filter zero state, search input)
- `backlog-copy-link.spec.ts` (3 tests)

These fail because the shared test server accumulates backlog state from other tests. No new research performed; the root cause is known from the item description.

---

## 6. Terminal Stress `5K lines/sec` (baseline `flaky`)

The `log-flood.spec.ts` test asserts `metrics.avgFrameTime < 100ms` (100ms per frame) under 5K lines/sec load. This is a throughput floor that depends on available CPU. It's classified `flaky` in the baseline (baseline class already accounts for it being non-deterministic). The gate failure at N=1 is entirely due to the 1/1 >= 2/3 comparator bug identified in §1. Fixing the comparator alone resolves this finding — the test does not need changes.

---

## Summary of Fix Surfaces

| Finding | File to change | Type |
|---|---|---|
| Comparator N=1 flaky-class | `scripts/e2e-baseline-compare.ts` + test fixtures | Logic fix |
| Comparator test coverage | `tests/e2e/baseline/e2e-baseline-compare.test.ts` | Test update |
| leader-command-bar race | `tests/e2e/leader-command-bar.spec.ts` (`gotoHome`) | Test fix |
| terminal-resync timeout | `tests/e2e/terminal-resync-banner.spec.ts` | Timeout increase |
| repo-path-picker geometry | `web-app/src/` (CSS/layout) + possible `bun-expected-diff.json` | CSS fix or list entry |
| backlog shared state | Separate tracking issue | Deferred |
| log-flood flaky | No change needed (comparator fix resolves it) | — |
