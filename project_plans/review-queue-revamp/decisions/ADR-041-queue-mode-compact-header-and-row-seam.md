# ADR-041: Route-scoped compact header and a component seam for the dense queue

**Status**: Proposed, amended 2026-12-17 (decision 2 superseded; final layout subject to design rounds R2-R4; R1 picked: V3 desktop master-detail, V2 phone tray)
**Date**: 2026-12-16
**Project**: review-queue-revamp

## Context
`ReviewQueuePanel.tsx` is 1961 lines with ~60 hooks. `components/layout/Header.tsx` is shared by all routes, and many pages compute height from `var(--header-height)` (pitfalls.md B2). On a 390 px phone the top Header is already hidden below 900 px, yet `page.css.ts` still subtracts `--header-height` (research/ux.md section 1, to be confirmed in Story 2.1). Collapse-on-scroll changes layout height at runtime, which feeds ResizeObserver and terminal refit loops (pitfalls.md A5).

## Decision
1. **Isolate via seam.** Build `ReviewQueueRow`, `QueueStrip`, `LaneChip` and `QueueDetailHeader` as new files under `web-app/src/components/sessions/queue/`. The panel only chooses between legacy and dense markup via a `QueueDensityMode` sum type derived from `review_queue_dense_layout`. Panel growth budget: <= 30 lines.
2. **Reclaim the unused header height on every width; no Header edit (amended 2026-12-17).** The original text assumed a shared `Header` renders above the page on desktop and compaction is mobile-only. That premise is false: `RootShell` mounts `CockpitShell` (left `DrawerNav` plus fixed `BottomNav`) and no non-test code imports `components/layout/Header` (checked again after merging `origin/main` on 2026-12-17: the only `<Header` hit is an unrelated local component at `app/settings/features/page.tsx:301`; see `design/measurements.md` section 3). Yet `review-queue/page.css.ts` still subtracts `--header-height` (`globals.css:74`, 4rem; `:179`, 3.5rem at max-width 1024 px) from `.page` height and pads the modal by it. Result: 64 px of dead space at the bottom on desktop and a 64 px band above the modal, and on phones a page 16 px taller than its cockpit container (clipped by `mainContent` overflow). Decision: under `review_queue_dense_layout`, `QueueModeFrame` sets `--header-height: 0px` on its own wrapper (precedent: `JumpToSessionPanel.css.ts:126`), so the queue page and modal fill the cockpit at all widths; on phones the page height is the cockpit's own (`--viewport-height` minus the BottomNav, which the V2 action tray sits above). The var is scoped to the wrapper, so other routes are untouched and need only a non-regression snapshot test; `Header.tsx` and the global var are not edited. Flag off keeps the legacy calc exactly. A real-browser check that no header renders on desktop is part of Story 1.3's run (screenshot at 1440 and 390 recorded in the findings note) before Story 4.4 starts. No collapse-on-scroll; the phone strip is a single sticky 52 px element reserved at full height (R1 pick).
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
- The owner picked desktop master-detail (V3) and the phone strip plus bottom action tray (V2) in R1 (`design/mockups/r1-structure/decision.md`); both fit these seams. Row, strip, lane, tray and detail-pane components stay under `components/sessions/queue/`.
- Amendment cost: Story 4.4 now covers all widths, not just below 900 px, so its test matrix adds desktop and the 900-1024 px band.

## Amendment (2026-12-17): actual panel growth and follow-ups
- **Growth budget missed.** Decision 1 budgeted `ReviewQueuePanel.tsx` at <= 30 lines of growth. Measured with `git diff --shortstat aeb647e51^ origin/main -- web-app/src/components/sessions/ReviewQueuePanel.tsx` (the first revamp commit's parent against main): 1961 to 2123 lines, +162 net (307 insertions, 145 deletions).
- **Why.** The dense layout needed about 15 inline `dense` / `density === "dense"` branches inside the panel (row rendering, tray, live region, write gate, filter shell, header). Extracting them while the flag was still being proven would have moved legacy code too, so extraction was deferred and flag-off output stayed byte-identical.
- **Follow-up.** Extract `DenseQueueBody`, `useQueueFilters` and `useQueueDecisions` from the panel: [#2110](https://github.com/tstapler/stapler-squad/issues/2110).
- **Related owner item.** The window-level `]` `[` `?` shortcuts have no WCAG 2.1.4 remap (R4 spec owner item 8): [#2111](https://github.com/tstapler/stapler-squad/issues/2111).
