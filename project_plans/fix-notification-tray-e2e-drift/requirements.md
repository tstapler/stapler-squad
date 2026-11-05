# Requirements: fix-notification-tray-e2e-drift

## Background

After the Next baseline was recorded at commit `961107063992cfb0be2fbce94e86bdd698f64e18`, triage
(`tests/e2e/baseline/baseline-fail-triage.json`) confirmed 31 baseline rows of class `fail` in
the `notification-tray-drift` category. These rows span six spec files and two Playwright projects
(chromium and chromium-dom), confirmed at
[GH issue #1184](https://github.com/tstapler/stapler-squad/issues/1184).

## Affected specs and row counts

| Spec file | Failing rows |
|---|---|
| `notification-contrast-over-xterm.spec.ts` | 12 |
| `notification-a11y-matrix.spec.ts` | 8 |
| `approval-ci-block.spec.ts` | 4 |
| `notification-tray-variants.spec.ts` | 3 |
| `notification-tray-bulk.spec.ts` | 2 |
| `notifications-needs-decision.spec.ts` | 2 |
| **Total** | **31** |

## Root-cause groupings (from triage analysis)

### Group A — What-Changed banner interaction on V2 portrait (18 rows)

Affects: `notification-a11y-matrix.spec.ts` (all 8 rows) and
`notification-contrast-over-xterm.spec.ts` (all 12 rows).

Both spec files call `tray.dismissWhatChanged()` after opening the tray. The
`dismissWhatChanged()` helper checks `isVisible()` on `tray-what-changed-dismiss`, then:
- If not visible: returns early.
- If visible: calls `expandIfPeek()` (which clicks `tray-expand` if `data-sheet='peek'`),
  then clicks the dismiss button.

On V2 portrait (390×844), the tray opens as a bottom sheet in **peek** mode (~220 px), where
the scroll region has 0 px effective height. The `WhatChangedCard` and its dismiss button live
inside `tray-scroll-head`, inside `tray-scroll`. Two failure sub-paths exist:

- **Path A1**: `isVisible()` returns `true` (Playwright sees the button in the DOM even though
  it is clipped). `expandIfPeek()` runs, clicks `tray-expand`. If the expand animation or
  attribute update does not complete within the Playwright timeout, the subsequent
  `dismiss.click()` times out.
- **Path A2**: `isVisible()` returns `false` (clipped scroll area, 0 px height). `dismissWhatChanged()`
  returns early. Subsequent `expect(tray.rows.first()).toBeVisible()` assertions timeout because
  the tray is still in peek mode and rows are not visible.

The same group covers `notification-tray-bulk.spec.ts`'s `openTray()` helper (which also calls
`dismissWhatChanged()` and then expects tray content).

### Group B — Offline banner timing on V1 desktop (1 row + duplicates)

Affects: `notification-tray-variants.spec.ts` test
`tray_should_show_offline_banner_and_disable_dismiss_when_the_watch_stream_drops` (V1).

The test cuts WebSocket connections and calls `page.context().setOffline(true)`, then waits
30 seconds for `tray-banner-offline` to appear. The app only declares offline when the
WatchSessions stream has been down 10 s AND history fetches fail, OR the browser reports no
network. The 30 s timeout suggests the detection condition is not triggering reliably or within
the allotted window.

### Group C — Approval resolution badge on /notifications page (4 rows)

Affects: `approval-ci-block.spec.ts` tests `ApprovalBlock_should_AllowApproveAnyway_When_ReviewerOverridesBlock`
and `ApprovalBlock_should_RemainKeyboardOperable_When_ApproveDenyButtonsRendered` (× 2 projects).

Both tests:
1. Click "✓ Approve" → CI-block message appears (mocked 400 FailedPrecondition).
2. Click "Approve anyway" (mocked 200 `{}` response).
3. Expect `content.getByText("✓ Approved")` with `data-decision="allow"` to be visible.

The passing tests stop after step 1. The `resolvedApprovals` local state is updated after the
successful override call, and `NotificationItem` renders "✓ Approved" from that state.
Likely causes: the `acknowledgeNotification` call triggers a GetNotificationHistory re-fetch
that re-renders before the badge stabilizes, or the notification item leaves the visible area
(acknowledged toast removal races with the badge render).

### Group D — Phone chip behavior on V2 portrait (1 row + duplicate)

Affects: `notification-tray-variants.spec.ts` test
`entry_chip_should_be_absent_when_idle_then_a_single_stable_node_and_sheet_should_peek_then_expand_when_phone`
(V2). This test specifically validates phone-specific tray entry and sheet behavior and needs
its own investigation.

### Group E — BottomNav bell badge on V2 (2 rows)

Affects: `notifications-needs-decision.spec.ts` test
`header count and BottomNav bell badge match within one poll cycle` (× 2 projects).

The test sets viewport to 390×844 (mobile), mocks 3 unread notifications, and expects both the
`notifications-unread-badge` header count and the BottomNav bell badge to show "3". The BottomNav
only renders at <900 px. Badge count mismatch or timing issue (badge renders before count loads).

## Acceptance criteria

1. All 31 baseline rows transition from `fail` to `pass` or `flaky` in a fresh baseline re-record.
2. `notification-a11y-matrix` V2-portrait tests complete without `dismissWhatChanged` timeouts.
3. `notification-contrast-over-xterm` V2-portrait tests complete without `dismissWhatChanged` timeouts.
4. `notification-tray-variants` offline-banner test passes within its 30 s timeout on V1 desktop.
5. `notification-tray-variants` phone chip test passes on V2 portrait.
6. `approval-ci-block` "AllowApproveAnyway" and "RemainKeyboardOperable" tests show "✓ Approved" badge.
7. `notification-tray-bulk` `clear_informational_should_delete_only_informational_rows_after_undo_window` passes.
8. `notifications-needs-decision` bell badge test passes on V2 (390×844).
9. No currently-passing spec is broken by these changes.
10. The `baseline-fail-triage.json` `notification-tray-drift` category is updated to reflect resolved rows.
