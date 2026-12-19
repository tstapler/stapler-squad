# Round 7 review: V2/V3 mobile and desktop mockups

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` at HEAD 2c04a1897 (V1 out of scope). Findings were formed from rendered output, axe, scripted interaction and a random-walk fuzz first; `review.md` and `review-round6.md` were read afterwards to check that earlier fixes held and that nothing below re-raises a listed item.

Counts: BLOCKER 0, MAJOR 0, MINOR 3, NIT 2.

## Method and results

- Rendered at 160, 195, 260, 320, 360, 375, 390, 430 px (list and detail frames), 195x422 (200% zoom of 390x844), 260x520, 844x390 landscape, and desktop 420, 520, 640, 760, 900, 960, 961, 1024, 1280, 1440, light and dark. Shots: `/tmp/claude-1000/s/549287872060/scratchpad/r7/sh1.png` (mobile default, 4 variants, both themes), `sh2.png` (24 V2 mobile states and layers), `sh3.png` (160-320 px), `sh4.png` (200% zoom, landscape, 260), `sh5.png` (desktop 1280 light/dark), `sh6.png` (desktop 900/520/420, pane overlay, terminal failed).
- axe-core 4.11 (copy from the website worktree; `web-app/node_modules` has none here): 276 runs (4 files x 30 states/layers/terminal variants x 2 themes at 390/1280, plus 4 files x 4-5 extra widths x 2 themes). First pass reported 52 `color-contrast` hits, all on frames captured 60 ms after a sheet or toast began its 180-200 ms fade; re-run of those 64 configs after 900 ms: **zero violations**. Non-text contrast (borders of buttons, chips, rows, pills, inputs vs their parent background, V2 mobile and desktop, both themes): all >= 3:1.
- Touch targets at every mobile width and landscape: all visible interactive elements >= 44x44 (desktop >= 24). No document horizontal overflow at any width. Only intentional clipping (chip row scroll, title ellipsis).
- Focus return after every overlay open/close path (Filter sheet, Lane sheet, More menu to Skip all / Help, Answer sheet, V2 desktop modal) via Close button, Esc and scrim click, in all four files: focus returned to the opener every time (36+ paths, all OK; V2/V3 mobile have no Help or in-frame detail overlay).
- Critical approval (`?sel=3`, all four files): Approve arms Cancel/Confirm with focus on Confirm; Confirm ignores a tap within 500 ms; Esc cancels and refocuses Approve; `j`, row tap disarm; `a`/`d`/`s` do nothing while armed; Confirm approves exactly that row.
- Fuzz (virtual clock and timers, patched copies in the scratchpad that only add a clock and a state getter; scripts `r7/fuzz.js`, `vclock.js`): 4 files x 150 sequences x 30 steps = **18,000 steps**; seeds 1000-1149 (V2 mobile 390x844), 2000-2149 (V3 mobile), 3000-3149 (V2 desktop, width toggled 1280/900), 4000-4149 (V3 desktop, toggled 1280/900); each sequence starts from a random initial param (none, state=new/stale/offline/stalelong/filtered/handled/actfail, sel=3, term=ended, lane=approval, autoadv=off). Actions per step: click a random visible control (55% biased to action/nav/Undo buttons), key (j k arrows a d s z Enter Esc ? [ ] Tab, 30% of a/d/s/Enter with `repeat`), wait 1 s or 7 s, search typing, answer text, resize across 960. Time advanced 0-1.5 s after each step.
  Invariants asserted after every step (all **held, zero hits**): no JS error; counts consistent across strip need, nav badge (mobile), lane chips, picker label, list aria-label, oldest age, `n/N` in detail header and tray; no row both removed and shown; current row never removed or hidden; exactly one `aria-current`; no armed Confirm on a different row or stale armed button; every action button label names the current item; no inert element without an overlay; no control outside the top overlay's frame reachable; focus inside the top overlay; at most one toast; offline/stale-long write buttons disabled; no Undo entry for a non-removed row; an action removes only the current row; Undo restores exactly the ids of the top entry and never restores spontaneously; no duplicate or burst announcements (live region), 0 hits.
  Violations seen: `undo-cur` 2/4/6/6 (m1 below), `focus-body` 16 in V3 desktop only, all immediately after a 1280 to 900 resize (m2 below). Two further flags were harness artifacts, not defects: "Undo toast without live undo" is the 20 ms grace before the expiry timer rewrites the toast to "Undo expired" (verified: 50 ms later the toast says "Undo expired" and the button is Close); "action removed 2 rows" is `?state=handled` auto-removing row 0 at 5 s while another row was skipped.
- Earlier-round fixes verified as held: focus manager (no focus loss except m2), armed reset by selection/lane/filter/layer, overlay manager (inert recomputed on every push/pop, toast stays above and reachable), per-skip Undo stack and "Undo skip"/"Undo expired" wording, V2/V3 behavioural parity (the page script is byte-identical in all four files; only markup and CSS differ).

## Findings

**m1. Undo can restore a row that the current lane or filter hides, with no signal.** All four files. REPRODUCED (fuzz seeds 1007, 1116, 2018, 2057, 3025, 3076, 4036, 4043; deterministic repro: V2 mobile, Skip "Rework queue strip", open the lane picker, choose Question, tap Undo).
Evidence: after Undo the live region says "Restored: Rework queue strip. 14 remaining." and the strip need count goes 13 to 14, but the Question lane still shows the same 3 rows and picker "Question 3", because `render()` falls back to the first visible row (`cur` is not the restored row). The same happens when a filter (Hide informational, search) hides the restored item. The operator is told something came back and cannot see it.
Fix: in `undo()`, if any restored id is not visible after `applyFilter()`, either `setLane('all')` and clear the hiding filter, or append "in All, hidden by the Question lane" to the message and live announcement; keep `cur` on the restored row when it is visible.

**m2. V3 desktop: widening or narrowing across 960 px while focus is inside the detail pane drops focus to `body`.** `v3-desktop.html`, 1280 to 900 px. REPRODUCED (fuzz 4001 step 16, 4007 step 9; scripted: focus the pane's Previous button, or the terminal, then resize to 900: `document.activeElement` is BODY and stays BODY).
Cause: the `matchMedia` change handler adds `closed` to `.cols` and calls `paneModal()` but never moves focus out of the now-hidden pane (`paneClose()` does, this path does not). This is the one remaining path where the "never body" focus manager of round 6 does not apply; UX-24/UX-29.
Fix: in the `mq` change handler, after `cols.classList.add('closed')`, focus `.title` of the current row (reuse `paneClose()`'s focus line) when the active element is inside `pane`.

**m3. At 200% zoom and narrower, the V2 mobile action tray orphans the Next button on its own full-width row.** `v2-mobile.html` list frame, 195x422 and 260x520 (also 160 to 260 wide). REPRODUCED (`sh4.png`, first and sixth frames; `sh3.png`).
Evidence: five tray buttons wrap as `‹ Deny` / `Approve Skip ›` at 195 px and `‹ Deny Approve Skip` / `›` (full-width, 56 px) at 260 px. At 195x422 strip (99 px) plus tray (103 px) leave a 220 px list, 52% of the viewport (measured `.list` height 220 of 422). 200% zoom is the UX-32 case.
Fix: below 260 px lay the tray out as a 2-column grid with Prev/Next side by side in one row and the two or three actions in the other, or fold Prev/Next into the target line row.

**n1. NIT: V2 mobile landscape (844x390) clips the position count.** `v2-mobile.html` list frame, 844x390. REPRODUCED (clip metric `.tgt` 268 px of text in 230 px; `sh4.png` seventh frame reads "Acting on: Rework queue strip · 6 of…"). The "6 of 20 in All" the target line exists to show is the part that is cut. Fix: truncate the title, not the count (`flex` with `min-width:0` on the title span, count `flex:none`).

**n2. NIT: at 160 px the strip wraps to two rows (75 px) and the tray to three rows.** `v2-mobile.html` 160x700 (`sh3.png`). REPRODUCED. 160 px is below any device viewport and only reachable at about 250% zoom of a 390 px phone; list is left with about 4 rows. Fix: accept, or hide the lane picker label to its count at this width.

## Non-findings checked

- "needs AskSnippet" chips on Idle/Complete/Uncommitted/Question rows are the sanctioned mockup placeholder (UX-8), not raised.
- V3 mobile list has no tray at any width (actions only in the detail frame) by design; V2 and V3 share one script, so no logic divergence was found.
- Rows, tray, sheets and toast render consistently in dark; no dark-only contrast failure.
- No re-raise of any "Decisions for the owner" item.

Classes with zero findings: BLOCKER, MAJOR, axe/WCAG AA violations, target size, horizontal overflow, focus return for overlays, announcement duplication, count consistency, armed-Critical state, inert-trapped state, JS errors.
