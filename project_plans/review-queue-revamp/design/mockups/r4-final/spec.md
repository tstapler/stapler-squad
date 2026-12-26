# R4 final spec: review queue hi-fi decisions and accessibility contract

Story 2.5 (plan `implementation/plan.md`, "Story 2.5"). Date 2026-12-17. This is a spec doc built from the R1-R3 decision files and the shipped code; it has no new mockup pages beyond `index.html` (links only). axe on static HTML (Task 2.5b) and the scoped ux-expert pass were not run for this doc.

**Owner sign-off: PENDING (never defaulted)**

Status legend: BUILT = present in `web-app/src` on `main` at `aede8fe2d` (file named); PLANNED = Story 4.6f or later; OPEN = needs an owner decision.

## 1. Hi-fi decisions

| Round | Decision | Status | Source |
|---|---|---|---|
| R1 structure | Desktop V3 master-detail (list left, ask panel + terminal in a right pane, pane becomes a modal at 960 px and below); phone V2 (52 px strip, lanes behind a picker, bottom action tray above BottomNav) | Owner pick 2026-12-17 | `r1-structure/decision.md` |
| R2 row anatomy | E: D's age column, literal "Severity not recorded" under it, chip leads the ask. A is the fallback | PROVISIONAL (stop rule, no independent review of E) | `r2-rows/decision.md` |
| R3 detail | Per-surface `DefaultTab` (below); history `replace` for stepping and desktop pane selection with one `push` when detail opens from the list on phone or modal; "Resolved elsewhere" offers **Show** (read only), not Undo; Prev/Next stepper row above the actions on phone | PROVISIONAL (stop rule) | `r3-detail/decision.md` |

DefaultTab per surface and reason (R3 recommendation, provisional):

| Surface | Reason | DefaultTab |
|---|---|---|
| Phone and desktop modal (960 px and below) | hook-backed approval, question, plan review, owner action | `summary` |
| Phone | stuck, error, idle, complete, uncommitted | `terminal` until AskSnippet (Story 4.2) ships |
| Desktop wide pane (above 960 px) | all | `split` |

Layout stays behind `review_queue_dense_layout` (default off); this spec does not flip any default.

Breakpoints in code: `max-width: 900px` for the phone chrome (`QueueActionTray.css.ts:16`, `QueueModeFrame.css.ts:17`, `QueueChrome.css.ts:120`), `max-width: 768px` for the legacy page (`app/review-queue/page.css.ts`), outer 390 px phone width in the mockups. Header-height caveat: `design/measurements.md` section 3 (the shared Header is not mounted; ADR-041 needs an amendment before Story 4.4 compaction is called done).

## 2. Heights and targets (measured or stated in code)

| Element | Value | Source |
|---|---|---|
| Phone strip | 52 px (`minHeight`) | `QueueChrome.css.ts:9`, R1 decision |
| Detail header | 56 px (`minHeight`) | `QueueDetailHeader.css.ts:8` |
| Row | `minHeight` 76 px (grows with scaled text) | `ReviewQueueRow.css.ts:22` |
| Lane chip, filter controls, tray steps, detail icon buttons, decision buttons | 44 px minimum | `QueueChrome.css.ts:22,50,71`, `QueueActionTray.css.ts:24`, `QueueDetailHeader.css.ts:31`, `QueueDecision.css.ts:9` |
| Bottom chrome on phone detail | 171 px (stepper placement) = 107 px tray + 64 px nav; list tray 79 px + nav = 143 px | `r3-detail/decision.md` measured table, `r1-structure/decision.md` |

## 3. Accessibility contract

1. **List semantics.** Rows are buttons inside `role="listitem"` wrappers (`ReviewQueueRow.tsx:36`); the selected row carries `aria-current="true"` (`:50`). OPEN from R2: `aria-current` vs `aria-pressed` vs listbox `option` was left to Story 4.6; code uses `aria-current`.
2. **Roving tabindex.** One tab stop in the list; arrows, Home, End, `j`, `k` move focus (`useRovingRows.ts`, handlers on the rows so a terminal or input elsewhere never sees them; modified keys and IME composition ignored). Position is announced as "Item N of M" after a 400 ms quiet period.
3. **Live regions.** Position/resolved-elsewhere announcements and the status slot use `role="status"` (`QueueLiveRegion.tsx:8` polite + atomic; `QueueStrip.tsx:34`); skip and undo notices keep a mounted polite region so late text is spoken (`QueueUndoSnackbar.tsx:37`).
4. **Focus on removal.** `useFocusRestoreOnRemoval` is called once, at `ReviewQueuePanel.tsx:506` (the legacy panel; the hook has its own unit test `lib/hooks/useFocusRestoreOnRemoval.test.ts`); `ReviewQueueRow.tsx` does not use it. In the dense queue, `useRovingRows.ts` only retargets the tab stop to the neighbouring row and announces "Resolved elsewhere. Item N of M" for removals this operator did not cause; it does not itself move DOM focus. Whether dense-mode focus lands on the neighbour after a removal is UNVERIFIED (no test found).
5. **Reduced motion.** Row hover transition only under `prefers-reduced-motion: no-preference` (`ReviewQueueRow.css.ts:37`); page modal/animation rules under `reduce` (`app/review-queue/page.css.ts:107,131`).
6. **Targets.** 44 px minimum for every touch target (section 2). Swipe is an accelerator only and never approves, denies or skips; Prev/Next buttons are the single-pointer alternative (R3 H5, PENDING owner).
7. **Blocked actions.** When writes are off (offline, stale beyond 4 minutes, no permission) actions use `aria-disabled="true"` plus `aria-describedby` pointing at the reason note, not `disabled`, so they stay focusable and explained (`QueueDecisionActions.tsx:37`). The note is `role="status"` (`:69`).
8. **Dialogs.** Filter sheet is `role="dialog" aria-modal="true"` and closes on Escape (`QueueFilterSheet.tsx:29-31`). Lane chips use `aria-expanded` + `aria-controls` (`LaneChip.tsx:21`).
9. **Single-character shortcuts (WCAG 2.1.4).** Only `j`/`k` are row-scoped (handlers on the rows). `]`, `[` and `?` are window-level (`useReviewQueueNavigation.ts:113-131`, `CockpitShell.tsx:42-50`), so they do not meet the "active only on focus" route and there is no remap today: OPEN owner item (remap, modifier, or a setting to turn them off). Undo is Ctrl/Cmd+Z, deliberately not a bare letter (`QueueUndoSnackbar.tsx:19`). Also a gap: Escape does nothing when a button or row has focus, because `useKeyboard` skips BUTTON/A/`role=button` targets (`app/review-queue/page.tsx:186-192`).
10. **Contrast.** Text >= 4.5:1, non-text >= 3:1 in both themes; severity and reason are never colour-only (`design/ux.md` UX-31). Not measured in a browser for the final pages: UNVERIFIED.
11. **Leaving the terminal by keyboard: OPEN.** Escape must reach the agent (interrupt), so the mockups use F6 plus a visible "Leave terminal" button. Whether F6, Tab or another chord is free in the real terminal component is UNVERIFIED (R3 open issues). Owner/R4 decision required; the button is the minimum that satisfies WCAG 2.1.2 (no keyboard trap).
12. **Not tested** with a real screen reader or device (`design/device-checklist.md`).

## 4. Key map

Inactive while a terminal, input, textarea, select or `.xterm` has focus unless noted.

| Key | Effect | Status | Where |
|---|---|---|---|
| `j` / `ArrowDown` | Focus next row | BUILT (row focus only) | `useRovingRows.ts` MOVES |
| `k` / `ArrowUp` | Focus previous row | BUILT (row focus only) | same |
| `Home` / `End` | First / last row | BUILT (row focus only) | same |
| `Enter` | Activate the focused row (open detail); rows are buttons | BUILT (native button) | `ReviewQueueRow.tsx` |
| `]` / `[` | Next / previous item in the one sequence (sessions, then questions, then plans); a question or plan opens its backlog item | BUILT (4.6e/4.6f, dense only): `useQueueDenseKeys` claims the event, so `[` no longer toggles the nav drawer on this route; legacy keeps `useReviewQueueNavigation` | `components/sessions/queue/useQueueDenseKeys.ts`, `buildQueueSequence.ts`; audit `implementation/findings-4.6a-shortcut-audit.md` |
| `?` | Shortcut help | BUILT (4.6f, dense only): one owner, the page dialog listing `queueKeyMap.ts`; the claimed event never reaches the cockpit overlay. Works with a row focused | `useQueueDenseKeys.ts`, `QueueShortcutHelp.tsx` |
| `Escape` | Close help, else close detail; closes filter sheet | BUILT; does not fire when a row/button is focused (`useKeyboard` skips BUTTON/A targets) | `app/review-queue/page.tsx:186-192`, `QueueFilterSheet.tsx:29` |
| `Ctrl/Cmd+Z` | Undo skip / dismiss resolved-elsewhere notice while the snackbar is up | BUILT | `QueueUndoSnackbar.tsx:25` |
| `a` | Approve focused row (hook-backed approvals only) | NOT BOUND in 4.6f: the owner has not confirmed the map (section header says OPEN); a bare letter that approves needs the write gate, per-ask identity, Undo and a WCAG 2.1.4 remap or off switch designed together. Not listed in `?` | audit: unbound elsewhere |
| `d` | Deny focused row | NOT BOUND in 4.6f; same reason | audit |
| `s` | Skip focused row | NOT BOUND in 4.6f; same reason (no conflict: `s` is `DiffPane.tsx:84`, context `diff`) | audit |
| `z` | Bare-letter undo | DROPPED: Ctrl/Cmd+Z stays the only undo chord (WCAG 2.1.4) | `QueueUndoSnackbar.tsx:19` |
| `t` | Open terminal (D1 "Open terminal") | PLANNED; no binding found by `grep` in `web-app/src/components/sessions/queue` or `app/review-queue` | R3 mockups |
| `Shift+Arrows` | Next / previous item while an item is open | BUILT (earlier audit missed it): `useReviewNavKeys.ts` on `SessionDetailView` window keydown, now over the one sequence in dense; listed in `?` (INFERRED live from the code; no e2e presses it) | `components/sessions/useReviewNavKeys.ts` |
| `Enter` / `Shift+Enter` = approve/deny | The legacy page help advertises it; no handler found | Removed from the dense `?`; legacy help text left as is (flag-off is byte-identical) | audit |
| `F6` | Leave terminal (mockups only) | OPEN, see section 3 item 11 | R3 open issues |

Resolved in 4.6e/4.6f (dense only): `?` has one owner; `[`/`]` stay and no longer toggle the drawer on this route; the stale Enter/Shift+Enter line is gone from the dense help. Still open for the owner: confirm `a`/`d`/`s`/`t` (and how a bare letter is remappable or switched off) before any is bound; `[`/`]`/`?` remain window-level, so item 9's WCAG 2.1.4 remap decision still stands.

## 5. Token usage

`vars.*` tokens used by `components/sessions/queue/*.css.ts` (counted by `grep -rhoE "vars\.[a-zA-Z.]+"`): `color.textSecondary` (11), `color.primary` (9), `color.textPrimary`, `color.cardBackground`, `color.borderStrong` (6 each), `color.borderSubtle` (5), `color.hoverBackground` (3), `color.textDisabled`, `color.primaryText`, `color.modalBackground` (2 each), one each of `color.warningText`, `color.warningBg`, `color.overlayBackground`, `color.background`, `color.accentBg`; `fontSize.sm` (12), `lg` (5), `xs` (3), `xl` (2), `base` (1); `fontWeight.bold` (4), `semibold` (3); `radii.md` (5), `lg` (3), `sm` (2); `font.mono` (1). Pressed and expanded states use `color.primary` / `color.primaryText` (`QueueChrome.css.ts:32`). Files: `QueueChrome`, `QueueActionTray`, `QueueDetailHeader`, `QueueDecision`, `QueueModeFrame`, `AskPanel`, `ReviewQueueRow`. New styles use vanilla-extract with these tokens only (`docs/reference/css-architecture.md`); no raw colours.

## 6. Measured budgets

| Budget | Value | Source |
|---|---|---|
| Phone top chrome (V2) | 52 px = 6.2% of 844 (V1 96 px, 11.4%); ux target <= 25% | `r1-structure/decision.md`, `design/ux.md` UX-1 |
| Legacy phone top chrome, derived | about 190 px best case, 300 px with one inline card | `design/measurements.md` s1 (DERIVED, not rendered) |
| Rows visible, R2 E | phone 8, 1440 pane open 11, 1280 9, 1024 9 (UX-2 needs 5) | `r2-rows/decision.md` |
| Terminal cost, flags `terminal_ws_pool` + `ghostty_renderer` on | first select 417/1177 ms desktop, 331/1264 ms mobile (p50/p95); pool-warm re-select 62/118 and 48/48 ms | `r3-detail/decision.md`, `implementation/findings-1.3-baseline.md` |
| Neighbour prewarm, fresh server, stepping | p50 455 ms off vs 299 ms on (n = 22 each); p95 not reliably improved (496 vs 575) | `implementation/findings-3.7-latency-results.md` |
| Targets | next-item p50 < 300 ms, p95 < 1 s; mobile chrome <= 25% | plan Story 5.5 |

Dashboard row for the select-to-ready stages: `docs/reference/terminal-latency-telemetry.md`.

## 7. Open owner items

1. Owner sign-off on this spec (PENDING; `decision.md` must say "approved for implementation").
2. R2 E and the R3 table are provisional by stop rule; confirm or override.
3. Leaving-terminal chord: F6, another chord, or button only.
4. Key map: `a`/`d`/`s`/`t` confirmation, drop bare `z`, `[`/`]` vs drawer conflict, `?` single owner, stale Enter/Shift+Enter help line, Shift+Arrows.
5. ADR-041 amendment: the shared Header is not mounted (`design/measurements.md` s3).
6. Story 4.2 AskSnippet (TRIGGERED) for non-approval ask text.
7. Stale rule (60 s stale, writes off after 4 min) is untested against real poll cadence.
8. WCAG 2.1.4: `]`/`[`/`?` are window-level with no remap or off switch; Escape does nothing on a focused button.
9. H3, H4, H5, H8 hypothesis outcomes need a real phone and a screen reader.
10. Scoped ux-expert review and axe on static HTML (Tasks 2.5b) not yet run.
