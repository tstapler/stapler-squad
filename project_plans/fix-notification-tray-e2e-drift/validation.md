# Validation: fix-notification-tray-e2e-drift

## Adversarial review

### Challenge 1: Track A "suppress the banner" hides real regressions

**Objection**: Pre-seeding `ssq.notifications.whatChangedSeen = "true"` means the
`WhatChangedCard` never renders during tests. If a future change breaks the banner, no
test will catch it.

**Response**: The banner is already covered by `NotificationPanel.test.tsx` (unit tests for
`tray-what-changed` and `tray-what-changed-dismiss`) and `NotificationPanel.safety.test.tsx`.
The e2e specs in question (`notification-a11y-matrix`, `notification-contrast-over-xterm`,
`notification-tray-bulk`) are testing a11y contrast, viewport layout, and bulk-clear actions
— not the banner itself. Suppressing it in those specs correctly isolates the feature under
test. The banner itself can be exercised by a dedicated e2e spec if needed.

**Verdict**: Challenge does not invalidate the fix. Document the rationale in the addInitScript
comment.

### Challenge 2: Track C mock addition may break passing tests

**Objection**: Adding `MarkNotificationRead` as a mocked route inside `approval-ci-block.spec.ts`
could cause unintended side-effects for the 3 currently-passing tests in the same file.

**Response**: The mock should be added only inside the two failing tests
(`AllowApproveAnyway`, `RemainKeyboardOperable`), not in `beforeEach`. This scopes the
mock to exactly the tests that need it. The other tests (ShowInlineExplanation, etc.) follow
the same approve-then-CI-block path and do NOT click "Approve anyway", so `acknowledgeNotification`
is never called in those tests — no interference.

**Verdict**: Challenge is valid but manageable with test-scoped (not file-scoped) mock setup.

### Challenge 3: Track B timeout increase is a band-aid, not a fix

**Objection**: Increasing the `tray-banner-offline` timeout from 30 s to 45 s merely makes
the test slower; the underlying detection gap may eventually cause CI timeouts or still fail
on slow machines.

**Response**: The 30 s timeout is generous for a 10 s detection condition; under normal load
this should be enough. The CI runner variability (observed in the baseline run data) accounts
for most of the gap. If the test still fails at 45 s, Track B step 3 (dispatch `offline` event
directly) provides a deterministic fallback that eliminates the timer dependency entirely —
this is the same approach used in the existing `offline`-event-based tests in other spec files.

**Verdict**: Challenge is valid. The plan should commit to Step 3 as the fix (not just Step 1)
if Step 1 alone does not resolve it.

### Challenge 4: Track E locator change breaks future badge assertions

**Objection**: Replacing `getByLabel(/^\d+ unread$/)` with a text-based or testid-based
locator could become fragile if the badge markup changes.

**Response**: The correct approach is to use the outer button's `aria-label` attribute (which
already contains the count as "3 unread" in the string "Notifications (3 unread, 1 need you)").
Using `getByTestId("nav-alerts")` and then asserting on the `aria-label` attribute value via
`expect(bellBadge).toHaveAttribute("aria-label", /3 unread/)` is both stable and semantically
correct — it verifies the same accessibility label that screen readers announce.

**Verdict**: Challenge is valid — do not use a text locator. Use attribute assertion on the
button's `aria-label`.

## Pre-merge checklist

- [ ] `cd tests/e2e && bun run test --grep "notification-a11y-matrix"` → 0 failures
- [ ] `cd tests/e2e && bun run test --grep "notification-contrast-over-xterm"` → 0 failures
- [ ] `cd tests/e2e && bun run test --grep "approval-ci-block"` → 0 failures
- [ ] `cd tests/e2e && bun run test --grep "notification-tray-variants"` → 0 failures
- [ ] `cd tests/e2e && bun run test --grep "notification-tray-bulk"` → 0 failures
- [ ] `cd tests/e2e && bun run test --grep "notifications-needs-decision"` → 0 failures
- [ ] `make lint` passes (no TypeScript errors in modified spec files)
- [ ] `baseline-fail-triage.json` updated: `notification-tray-drift` row count revised
- [ ] No currently-passing spec shows a new failure (run full suite or targeted before/after)

## Requirement traceability

| AC# | Requirement | Track |
|---|---|---|
| 1 | 31 rows → pass/flaky | A, B, C, D, E |
| 2 | a11y-matrix V2 no timeout | A |
| 3 | contrast V2 no timeout | A |
| 4 | offline banner 30 s | B |
| 5 | phone chip V2 | D |
| 6 | AllowApproveAnyway/Keyboard badge | C |
| 7 | tray-bulk clear_informational | A |
| 8 | BottomNav badge V2 | E |
| 9 | No regressions | pre-merge checklist |
| 10 | triage JSON updated | F |
