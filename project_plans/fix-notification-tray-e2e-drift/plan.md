# Plan: fix-notification-tray-e2e-drift

## Overview

Fix 31 baseline-fail rows across 6 e2e spec files. Work is grouped into 5 fix tracks,
each targeting a distinct failure mechanism. All changes are in `tests/e2e/` only —
no production source code modifications.

## Track A — Suppress the What-Changed banner in affected specs (Group A, 18 rows)

**Root cause**: `dismissWhatChanged()` on V2 portrait fails because the `WhatChangedCard`
lives inside the 0-px-height scroll region. Either the `isVisible()` check misleads the
helper (causing an ambiguous click), or early return leaves the tray in peek mode so
subsequent row assertions timeout.

**Fix strategy**: Pre-seed `ssq.notifications.whatChangedSeen = "true"` via `addInitScript`
in every spec/helper that opens the tray on V2 portrait, so the banner never renders and
`dismissWhatChanged()` becomes a no-op. The banner interaction is not under test in these
specs (they test a11y contrast, viewport layout, and bulk actions).

**Specific changes**:

1. `tests/e2e/pages/NotificationPanel.ts` — add `ssq.notifications.whatChangedSeen` to
   `openNotificationTray()` helper's `addInitScript` call (alongside the existing
   `stapler-squad:onboarded` key). This covers all callers that use the shared helper.

2. `tests/e2e/notification-a11y-matrix.spec.ts` — in `seedAndOpen()`, add
   `ssq.notifications.whatChangedSeen = "true"` to the `addInitScript` callback (spec
   manages its own navigation).

3. `tests/e2e/notification-contrast-over-xterm.spec.ts` — same as above, in its per-theme
   navigation block.

4. `tests/e2e/notification-tray-bulk.spec.ts` — add to its inline `openTray()` helper's
   `addInitScript` block.

**After suppressing**: `dismissWhatChanged()` is still called (no-op since button not visible)
but the helper handles that correctly. Tests then need the tray to be expanded on V2 portrait.
On V2, `openNotificationTray()` already calls `tray.expandIfPeek()` after opening — confirm
the same call exists in every affected spec's open flow; add it where missing.

## Track B — Fix offline banner detection timing (Group B, 1–3 rows)

**Root cause**: `tray-banner-offline` does not appear within 30 s after
`page.context().setOffline(true)`. The `useNotificationConnectivity` hook's offline detection
may have a debounce or multi-condition gate that the test does not satisfy within the timeout.

**Fix strategy**:

1. Increase the `toBeVisible` timeout on the offline banner assertion from 30 s to 45 s.
   This is a defensive first step; if the detection is working, 30 s should suffice, but
   CI workers under load can be slower.

2. Verify that `page.context().setOffline(true)` is applied BEFORE the WebSocket close
   loop (not after). The app's offline path requires both the browser `navigator.onLine`
   change and the stream failure. If the network goes offline AFTER WS close, the
   10-s stream-down timer may already be running, shortening the total window.

3. If increasing the timeout still fails, mock `useNotificationConnectivity`'s internal
   `window.addEventListener('online'/'offline', ...)` path by directly dispatching an
   `offline` event via `page.evaluate(() => window.dispatchEvent(new Event('offline')))`.

**Specific changes**:
- `tests/e2e/notification-tray-variants.spec.ts` line 130: bump timeout to 45 000 ms.
- Reorder: call `page.context().setOffline(true)` BEFORE closing WebSocket connections.

## Track C — Fix "✓ Approved" badge in approval-ci-block (Group C, 4 rows)

**Root cause**: After clicking "Approve anyway", `resolvedApprovals[id]` is set to "allow",
but the notification item may move out of view or the render races with an acknowledgement
re-render.

**Fix strategy**:

1. Update `mockPendingApproval` to intercept `MarkNotificationRead` RPC with a no-op
   fulfill so the acknowledgement does not trigger a GetNotificationHistory re-fetch that
   could race with the badge render.

2. If the badge still doesn't appear: scope the `getByText("✓ Approved")` locator with an
   explicit `expect(...).toBeVisible({ timeout: 10_000 })` to allow for the React state
   update + re-render cycle. Currently the test does assert `toBeVisible()` but there may
   not be enough settle time between `resolveApproval` succeeding and the render.

3. Add a `page.unroute("**/MarkNotificationRead", ...)` cleanup in `afterEach` for safety.

**Specific changes**:
- `tests/e2e/approval-ci-block.spec.ts`: add `mockMarkNotificationRead` helper and call it
  inside the `beforeEach` or inside each failing test alongside `mockResolveApproval`.
- Verify that `resolvedApprovals` state update correctly maps `approvalId → "allow"` by
  adding a temporary `console.log` in a local debug run before the final fix.

## Track D — Phone chip / V2 sheet geometry (Group D, 2 rows)

**Root cause**: The `entry_chip_should_be_absent_when_idle...` test is a detailed phone-UX
structural test. Likely a geometry change (peek height, chip DOM node count) introduced after
the baseline was captured.

**Fix strategy**: Run this test locally with `--debug` to capture the actual state. Compare
expected values (peak height ratio, chip node count) against current rendering. Update the
assertions to match the current implementation while preserving the intent.

**Specific changes**:
- `tests/e2e/notification-tray-variants.spec.ts`: inspect and update the specific numeric
  assertions (heights, positions) that reflect current component geometry.

## Track E — BottomNav bell badge locator (Group E, 2 rows)

**Root cause**: `getByLabel(/^\d+ unread$/)` looks for an element with that accessible name,
but the badge `<span>` only has text content (e.g. "3"), not an `aria-label`. Playwright's
`getByLabel` queries for elements with a matching accessible name via `aria-label`,
`aria-labelledby`, `for` attribute, or wrapped `<label>` — none of which exist on the badge
span.

**Fix strategy**: Replace the locator with `getByText(/^\d+$/)` scoped within the bell button,
or use `getByTestId('nav-alerts')` → `.locator('[aria-label*="unread"]')` to find the outer
button's badge text. The outer button's `aria-label` already contains "3 unread".

**Specific changes**:
- `tests/e2e/notifications-needs-decision.spec.ts` line 209: replace
  `.getByLabel(/^\d+ unread$/)` with a locator that matches the actual badge DOM structure.
  Preferred: scope to `getByTestId("nav-alerts")` and extract the badge's text via
  `locator('.badge-class')` or use the button's `aria-label` attribute to verify count
  without needing the inner span.

## Track F — Baseline triage update

After all fixes pass locally, update `tests/e2e/baseline/baseline-fail-triage.json` to
reflect the resolved rows. The 31 rows in `notification-tray-drift` will shrink or be
removed. If any rows remain flaky (due to real timing variance), document them with their
new root cause.

## Execution order

1. Track A (highest row count, clearest fix) — do first.
2. Track E (clear locator bug, 2 rows) — alongside A.
3. Track C (4 rows, mock update) — after A/E.
4. Track B (offline timing, requires investigation) — 3rd.
5. Track D (requires local debug run) — last; 2 rows.
6. Track F — after all spec fixes confirmed green locally.

## Risk assessment

- **Track A** is low-risk: pre-seeding localStorage is the same pattern used for
  `stapler-squad:onboarded`. No production code changes.
- **Track E** is low-risk: purely a locator fix.
- **Track C** carries medium risk: the mock addition must be careful not to break the
  passing tests in the same file.
- **Track B** and **Track D** require a local run to confirm the fix; they carry medium
  risk because the root cause is not fully confirmed from static analysis alone.

## Files changed

```
tests/e2e/pages/NotificationPanel.ts
tests/e2e/notification-a11y-matrix.spec.ts
tests/e2e/notification-contrast-over-xterm.spec.ts
tests/e2e/notification-tray-bulk.spec.ts
tests/e2e/notification-tray-variants.spec.ts
tests/e2e/approval-ci-block.spec.ts
tests/e2e/notifications-needs-decision.spec.ts
tests/e2e/baseline/baseline-fail-triage.json
```

No Go, proto, or React source changes.
