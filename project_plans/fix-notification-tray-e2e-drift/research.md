# Research: fix-notification-tray-e2e-drift

## Codebase findings

### dismissWhatChanged() — full call chain

`tests/e2e/pages/NotificationPanel.ts`:
```typescript
async dismissWhatChanged(): Promise<void> {
  const dismiss = this.tray.getByTestId('tray-what-changed-dismiss');
  if (!(await dismiss.isVisible().catch(() => false))) return;
  await this.expandIfPeek();
  await dismiss.click();
}
async expandIfPeek(): Promise<void> {
  if ((await this.tray.getAttribute('data-sheet')) === 'peek') {
    await this.tray.getByTestId('tray-expand').click();
    await expect(this.tray).toHaveAttribute('data-sheet', 'expanded');
  }
}
```

**Comment in source**: "A 390x844 peek sheet is all header (its scroll region is 0px tall), so the
card is clipped and the bottom nav sits where Playwright aims the click; expand first."

### WhatChangedCard render location

`web-app/src/components/ui/NotificationPanel.tsx`, line 630–636: `WhatChangedCard` is rendered
inside `cardsBlock`, which is inside `tray-scroll-head`, inside `tray-scroll` (the scrollable
container). On V2 portrait peek mode, `tray-scroll` has 0 px effective height; elements inside
it are clipped/invisible to Playwright.

### localStorage key controlling the banner

`web-app/src/lib/utils/deckSettings.ts`:
- Key: `ssq.notifications.whatChangedSeen`
- `readWhatChangedSeen()`: returns `true` if key === "true"
- `NotificationPanel.tsx` line 176: `const [whatChangedOpen, setWhatChangedOpen] = useState(() => !readWhatChangedSeen());`
- Tests set `stapler-squad:onboarded` in `addInitScript` but do NOT set `ssq.notifications.whatChangedSeen`.
- Each Playwright test context starts with a fresh localStorage, so the banner always appears
  unless the key is pre-seeded.

### tray-expand button existence

Present in `NotificationPanel.tsx` line 712, inside `{isBottomSheet && ...}` conditional.
`isBottomSheet` is true for V2 portrait (phone viewport). Button is in `sheetGrabberRow` which
is part of the fixed header area (above `tray-scroll`), so it IS accessible on peek mode.

### data-sheet attribute transitions

`NotificationPanel.tsx` line 690:
`data-sheet={isBottomSheet ? (expanded ? "expanded" : "peek") : undefined}`

On expand click, `setExpanded((v) => !v)` runs synchronously; the attribute should update on
next render. `expandIfPeek()` waits with `expect(this.tray).toHaveAttribute('data-sheet', 'expanded')`.

### Offline banner rendering

`NotificationPanel.tsx`: `<OfflineBanner online={!isOffline} testId="tray-banner-offline" />`

The `isOffline` state comes from `useNotificationConnectivity`. Comment in
`notification-tray-variants.spec.ts` line 128:
> "Cutting the sockets alone is not an outage: the app claims offline only when the stream has
> been down 10s AND history fetches fail (useNotificationConnectivity), or the browser reports
> no network. Take the network away."

The test already calls `page.context().setOffline(true)`. The 30 s timeout for
`tray-banner-offline` suggests `useNotificationConnectivity` takes >30 s to transition or the
browser-offline signal path has a delay.

### Approval resolution flow

`web-app/src/lib/hooks/useApprovalResolution.ts` line 94–99:
```typescript
await getClient().resolveApproval(create(ResolveApprovalRequestSchema, { approvalId, decision, overrideCiBlock }));
setResolvedApprovals(prev => ({ ...prev, [approvalId]: decision }));
setBlockedApprovals(prev => { ... delete next[approvalId]; return next; });
acknowledgeNotification(notificationIds);
```

After `setResolvedApprovals`, `NotificationItem` renders with `resolved="allow"`, showing
"✓ Approved". The `acknowledgeNotification` call removes the notification from the TOAST
queue (not from `notificationHistory`) and calls `markAsRead`. The notification remains in
`notificationHistory` and should still be visible in `notifications-content`.

The test mock `mockResolveApproval` checks request JSON: `body.decision === "allow" && !body.overrideCiBlock`.
If ConnectRPC encodes the request as binary protobuf (not JSON), `postDataJSON()` may return `{}`
for both the initial "✓ Approve" call AND the "Approve anyway" call. This means the CI-block
mock response (400) would NEVER fire, but the passing tests show it does fire — confirming
the Connect transport uses JSON encoding in the test environment.

After the successful override, `acknowledgeNotification` triggers `markAsRead`, which calls
`MarkNotificationRead` on the server. The GetNotificationHistory mock re-intercepts subsequent
polls and returns the original response (with `isRead: false`, no `approval_decision` metadata).
The `useEffect` in `useApprovalResolution` skips the seeded update (empty seeded map), so
`resolvedApprovals` stays as `{ [approvalId]: "allow" }`.

**Most likely root cause for Group C**: The `acknowledgeNotification` call causes a re-render
that races with or replaces the "✓ Approved" badge render. Alternatively, the notification
item scrolls out of view after acknowledgement. The `notifications-content` locator needs the
item to remain visible for the locator to succeed.

### BottomNav bell badge locator

`notifications-needs-decision.spec.ts` line 209:
```typescript
const bellBadge = page.locator('nav[aria-label="Bottom navigation"]').getByLabel(/^\d+ unread$/);
```

`web-app/src/components/layout/BottomNav.tsx` line 201–203: the badge span is rendered only
when `unreadCount > 0`. The `aria-label` on the outer button is
`Notifications (3 unread)` — the test anchors to the inner badge span with label `^\d+ unread$`.
If the badge span has no accessible name (no `aria-label`), `getByLabel()` won't find it.
The span has only a text node (`{capBadgeCount(unreadCount)}`), not an `aria-label`.

**Likely root cause for Group E**: `getByLabel(/^\d+ unread$/)` looks for an element with
that accessible label, but the badge span has TEXT content "3", not an aria-label. The correct
locator would be `getByText(/^\d+$/)` within the nav, or by role + name pattern.

### V2 portrait chip/sheet test

`notification-tray-variants.spec.ts`: "entry_chip_should_be_absent_when_idle..." tests that
the toast chip is absent at idle and that opening creates a stable single DOM node at the
peek height then expands. This is a detailed structural test whose failure likely involves
the bottom sheet geometry or the chip node stability logic added in a recent PR.

## External references

- Issue tracking: https://github.com/tstapler/stapler-squad/issues/1184
- Baseline triage: `tests/e2e/baseline/baseline-fail-triage.json`
- Baseline snapshot: `tests/e2e/baseline/next-e2e-baseline.json` (commit `9611070`)
