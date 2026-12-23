# Roll out the dense review-queue layout

The dense layout is behind `review_queue_dense_layout` (default off). With the flag off the page renders main's markup and styles; rollback is flipping the flag and reloading.

## Flags

| Flag | Default | Effect |
|---|---|---|
| `review_queue_dense_layout` | off | Dense rows, strip, lane chips, phone tray, desktop master-detail, viewport frame (this page) |
| `review_queue_snapshot_first` | off | No effect (registered, nothing reads it; ADR-042) |
| `review_queue_prefetch` | off | Sizes the next queue items' stream hubs ahead of time; works on its own, see use-review-queue-prefetch |

All three are live-settable in Settings -> Features. The web client reads them at page load, so reload every open tab after a flip. They are resolved in one place, `resolveReviewQueueFlags` (`web-app/src/lib/features/reviewQueueFlags.ts`).

## What the dense flag changes today

- `QueueModeFrame` sets `--header-height: 0px` on a `display: contents` wrapper at every width (the shared Header is mounted nowhere), reclaiming the 56-64 px the page used to subtract; other routes are untouched.
- The detail modal sizes from `--viewport-height` (so the soft keyboard shrinks it) and pads its bottom by the safe-area inset on phones. On phones the page height also subtracts the fixed bottom nav.
- `ReviewQueuePanel` renders `ReviewQueueRow` (row variant E, provisional) in an ARIA list with a single tab stop; `j`/`k`/arrows/Home/End move between rows. Actions appear on the current row only and use the legacy handlers.
- The header block (title row, stats, staleness line, oldest callout, new-items banner, filter toggle row) is replaced by one sticky 52 px strip: title, "N need you" (the needs-decision count), oldest age, Filter, and a "More actions" menu holding Auto-advance, Refresh, Skip all and Keyboard shortcuts. One status line below it shows offline, then stale data with Retry, then "N new, tap to show". Filter opens the existing filter controls (same state and URL keys) in a bottom sheet; Escape or Done closes it and returns focus to the Filter button.
- The three inline cards (questions, plans, working) collapse into one lane-chip row under the strip, shown only when a lane has entries.
  Deviation from R1 V2: the lanes are a chip row under the strip (about 60 px, absent when no lane has entries) rather than an "All N" picker inside it; the measured chrome fits the budget with it.
- Dropped in the strip, on purpose: the "Saved" flash after toggling Auto-advance (the menu item shows On/Off), and the legacy summary line with the working/stuck breakdown; the strip shows the needs-decision count only. The "oldest" age appears above 5 minutes, as the legacy callout did.
- Phone (900 px and below): a tray above the bottom nav acts on the highlighted row, so the in-row buttons are hidden. Approve and Deny for a hook-backed approval, Skip and Open otherwise, with ‹ › to move the highlight. It runs through the same decision runner as the row buttons, so per-ask identity, offline/stale gating, Undo and Retry behave identically. The list reserves room so the last row scrolls clear of it. The tray names the item (position, title, severity, ask), scrolls its row on screen before any action, and keeps focus on Prev/Next while the highlight moves. An auto-resolved row keeps Approve and Deny off. Only Approve, Deny and Skip leave the row on a phone; Create Rule, Create PR and the PR link stay in it.
- Desktop (above 960 px): master-detail. The list stays on the left and the detail (ask panel plus terminal) is a right pane instead of a modal; opening an item keeps focus in the list, `j`/`k` and clicks step the pane, and Escape closes it. At 960 px and below the detail is the modal again.
- `ReviewItem.ask_snippet` (server-populated, redacted, at most 160 runes) feeds the row's ask line when set.

- Approve and Deny are disabled with "Needs connection" while offline and "Needs fresh data" once a failing refresh is more than 4 minutes old; a second tap while sending is ignored, a failure shows Retry, and an already-resolved approval reads "Already handled". Skip removes the row at once and writes after a 6 s window; `z` or Ctrl+Z (or the Undo button) takes it back, and Skip all uses one Undo.
- Opening an item shows the queue detail: a compact header (Item N of M, Details to reveal the tab band, overflow for session actions), an ask panel that paints from row data, and on a phone an action tray with Prev/Next. Approval and question items open ask-first with no terminal until "Open terminal" (R3 provisional pick); other kinds open terminal-first; a wide pane shows both. A failed terminal reads "Terminal unavailable" with Retry while the ask stays usable.
- Opening a detail pushes one history entry, stepping replaces it, so one Back leaves the detail. On a touch device the terminal no longer takes focus (and raises the keyboard) when an item opens or advances; tap it to type.
- One ordered sequence (`buildQueueSequence`): queue sessions, then owner-action questions, then plan reviews. The detail Prev/Next, `]`/`[`, Shift+Left/Right, the tray's "Next:" label and "Item N of M" (header, tray, row announcements) all use it, so counts agree and stepping skips nothing. Stepping onto a question or plan opens its backlog item, leaving the page, as the lane chips do; `]` with nothing open opens the first item. Auto-advance after you resolve an item still moves between sessions only, so it never navigates away on its own. Working sessions are not in the sequence.
- The `?` overlay lists only keys that are bound (`queueKeyMap.ts`): `?`, Escape, `j`/`k`/arrows/Home/End on a focused row, Enter, `]`/`[`, Shift+arrows, Ctrl/Cmd+Z. It opens once (the cockpit overlay and the drawer toggle are suppressed for these keys on this route only) and works with a row focused. The old Enter/Shift+Enter approve/deny lines are not in it.
- Not bound: `a`, `d`, `s`, `t` and a bare-letter undo. R4 marks them open until the owner confirms the map, and a letter that approves needs its remap/off switch (WCAG 2.1.4) designed with the write gate. Use the row buttons or tray.
- The header's "Keyboard shortcuts" button dispatches a synthetic `?` on `window`; on the dense page that reaches the same handler, so it opens (or closes) this one help. The keys are ignored while another dialog, menu or the command bar is open (the queue's own detail modal and help dialog excepted). `]`, `[` and `?` are window-level with no remap or off switch yet: WCAG 2.1.4 owner item 8 in the R4 spec.

Not built yet: swipe (stays tap-only) and the optional history `replace` polish (4.8). Working sessions still open in the legacy detail.

## Roll out

1. Run the device smoke checks in `project_plans/review-queue-revamp/design/device-checklist.md` on a phone against a manual instance (ports 62871/62872), never `:8543`.
2. Enable `review_queue_dense_layout` in Settings -> Features and reload.
3. Check `/review-queue` at 390 px and at 1440 px: first row visible without scrolling, no clipped bottom edge. The phone chrome budget is 211 px (25% of 844) above the first row; `tests/e2e/review-queue-dense.spec.ts` asserts it, and measured numbers are in `project_plans/review-queue-revamp/design/measurements.md` ("Wired chrome measurements").

## Roll back

Disable the flag in Settings -> Features and reload. No data or schema changes are involved; `ask_snippet` is an additive proto field that older clients ignore.

## Row actions, focus and ordering (dense)

- Approve, Deny and the decision note appear in the selected row only between 900 and 960 px, where the detail is a modal and nothing else carries them. On a phone they live in the tray; beside the desktop pane they live in the pane. Create Rule and the PR controls stay in the row as a compact group, because they have no other home; rows without them render no action area.
- Opening a row beside the desktop pane keeps focus on the list, so `]`, `[`, `?` and Escape keep working; click the terminal or use Open terminal to type into it. Escape closes the phone detail dialog even when focus is on a button inside it.
- Medium and low approvals sort below stuck and error rows because the queue is severity-first in the legacy layout too; the dense layout does not change the order.
- The tray label is not a live region: moving the highlight would announce on every j/k press, and the row itself already takes focus.
- The reason filter labels `IDLE_TIMEOUT` as "Idle timeout" in the dense layout so the two idle chips are distinguishable; the legacy layout keeps "Idle" for both.

Create Rule sits beside the selected row as a compact "Rule" button (its accessible name stays "Create Rule"), so selecting a row never makes it taller. Create PR and the PR link share that slot on a completed row.

## Counts (all surfaces, either layout)

"Needs you" means priority above Low, and every surface uses that one number (`queueCounting.ts`): the strip, the Review badge in the header, bottom nav and drawer (so 46 informational items show a badge of 0 and the tooltip "Nothing needs you, 46 informational"), and the screen-reader announcement. Stepping and auto-advance visit needs-decision items first. The Working lane no longer lists sessions that are already in the queue.

Known and left as is: the notification tray handle can overlap the terminal toolbar on desktop, the Alerts badge can overlap the bell, and the phone detail header truncates long titles. All three sit in shared notification and detail components outside this layout. Desktop Tab order still starts in the sidebar; a skip link or route-entry focus would change legacy focus behaviour, so it is not done here.

