# ADR-041: Route-scoped compact header and a component seam for the dense queue

**Status**: Proposed (final layout subject to design rounds R1-R4)
**Date**: 2026-12-16
**Project**: review-queue-revamp

## Context
`ReviewQueuePanel.tsx` is 1961 lines with ~60 hooks. `components/layout/Header.tsx` is shared by all routes, and many pages compute height from `var(--header-height)` (pitfalls.md B2). On a 390 px phone the top Header is already hidden below 900 px, yet `page.css.ts` still subtracts `--header-height` (research/ux.md section 1, to be confirmed in Story 2.1). Collapse-on-scroll changes layout height at runtime, which feeds ResizeObserver and terminal refit loops (pitfalls.md A5).

## Decision
1. **Isolate via seam.** Build `ReviewQueueRow`, `QueueStrip`, `LaneChip` and `QueueDetailHeader` as new files under `web-app/src/components/sessions/queue/`. The panel only chooses between legacy and dense markup via a `QueueDensityMode` sum type derived from `review_queue_dense_layout`. Panel growth budget: <= 30 lines.
2. **Compaction is mobile-only; desktop keeps the shared Header.** `components/layout/Header.css.ts:45,50` sizes the Header from `var(--header-height)` and the Header renders in the layout outside the page wrapper, so a `QueueModeFrame` wrapper override would change the content's height math but not the real Header on desktop (overlap or gap). Below 900 px the Header is not rendered (`Header.css.ts:28`; the 900-1024 px band still renders it at `globals.css:177-181`'s 3.5rem, to be settled in Story 2.1), so there `QueueModeFrame` sets `--header-height` (and related layout vars) to match reality for the review-queue page only. On desktop the dense layout compacts inside the page (strip, rows) and `--header-height` is unchanged. A desktop header change, if R1 demands one, needs a layout-level route-scoped var set and removed on unmount plus a non-regression test for other routes. `Header.tsx` is not edited. No collapse-on-scroll; the strip is a single sticky ~48-56 px element reserved at full height.
3. **Viewport units.** Use `--viewport-height` everywhere in the queue (replacing raw `100dvh` in modal styles), keep safe-area bottom padding, and anchor bottom action areas in the flex layout rather than `position: fixed`.
4. **One row component** for mobile and desktop using vanilla-extract `recipe()` variants (jscpd gate), fixed row height with line-clamp, whole row >= 44 px target, roving tabindex list semantics.
5. Structure details (strip vs bottom tray, master-detail vs modal, swipe vs tap) are decided by owner picks in the design rounds and recorded in `design/mockups/*/decision.md`; this ADR fixes only the implementation seams so any pick fits them.

## Alternatives rejected
- **Refactor the panel first**: low churn plus flag rollout makes it poor value, and it delays the user-visible win.
- **Edit the shared Header / global `--header-height`**: regresses other routes.
- **Collapse-on-scroll header**: runtime layout change drives terminal resize storms and scroll anchoring jumps.
- **Separate mobile and desktop rows**: duplication trips jscpd and forks behavior.

## Consequences
- Legacy layout is untouched when the flag is off; rollback is a flag flip.
- New files add code but isolate it from the over-limit panel; non-queue routes need a snapshot test proving no change.
- If the owner picks desktop master-detail in R1, it reuses these seams instead of a rewrite.
