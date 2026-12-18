# Roll out the dense review-queue layout

The dense layout is behind `review_queue_dense_layout` (default off). With the flag off the page renders main's markup and styles; rollback is flipping the flag and reloading.

## Flags

| Flag | Default | Effect |
|---|---|---|
| `review_queue_dense_layout` | off | Dense rows, lane chips, viewport frame (this page) |
| `review_queue_snapshot_first` | off | Snapshot-first terminal attach (separate rollout) |
| `review_queue_prefetch` | off | Warm-set prefetch; has no effect unless snapshot-first is on |

All three are live-settable in Settings -> Features. The web client reads them at page load, so reload every open tab after a flip. They are resolved in one place, `resolveReviewQueueFlags` (`web-app/src/lib/features/reviewQueueFlags.ts`).

## What the dense flag changes today

- `QueueModeFrame` sets `--header-height: 0px` on a `display: contents` wrapper at every width (the shared Header is mounted nowhere), reclaiming the 56-64 px the page used to subtract; other routes are untouched.
- The detail modal sizes from `--viewport-height` (so the soft keyboard shrinks it) and pads its bottom by the safe-area inset on phones. On phones the page height also subtracts the fixed bottom nav.
- `ReviewQueuePanel` renders `ReviewQueueRow` (row variant E, provisional) in an ARIA list with a single tab stop; `j`/`k`/arrows/Home/End move between rows. Actions appear on the current row only and use the legacy handlers.
- The three inline cards (questions, plans, working) collapse into one lane-chip row.
- `ReviewItem.ask_snippet` (server-populated, redacted, at most 160 runes) feeds the row's ask line when set.

Not built yet: the strip with filter sheet and status slot wired into the panel, the detail header and action tray, the ask panel, and skip/undo. Those wait on the R3 and R4 design picks (`project_plans/review-queue-revamp/design/`).

## Roll out

1. Run the device smoke checks in `project_plans/review-queue-revamp/design/device-checklist.md` on a phone against a manual instance (ports 62871/62872), never `:8543`.
2. Enable `review_queue_dense_layout` in Settings -> Features and reload.
3. Check `/review-queue` at 390 px and at 1440 px: first row visible without scrolling, no clipped bottom edge.

## Roll back

Disable the flag in Settings -> Features and reload. No data or schema changes are involved; `ask_snippet` is an additive proto field that older clients ignore.
