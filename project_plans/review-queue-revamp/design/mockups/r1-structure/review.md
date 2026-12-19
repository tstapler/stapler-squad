# R1 structure mockups: UX review (V1, V2, V3)

Reviewer: ux-expert. Scope: the six files in this directory plus `decision.md`, checked against `design/ux.md` (P1-P10, UX-1..UX-39, H1-H9) and `design/measurements.md`. Advice only; the owner decides.

## How this was checked

- VERIFIED by running: headless Chrome (`--dump-dom` with a measuring script appended to scratch copies of each file, nothing in this directory was changed). Measured `getBoundingClientRect` for every button, chip, icon button, tray button and row; ran `:focus` on elements; computed WCAG contrast from the CSS hex values with the standard relative-luminance formula; screenshotted V1/V3 mobile and V3 desktop.
- 320 px reflow: headless Chrome will not open a window narrower than about 500 px, so I rendered each file in a 320 px wide iframe. The iframe viewport reports `clientWidth` 305 because the classic scrollbar takes 15 px, so the phone frame measured 273 px instead of the 288 px it would have at a true 320. The clipping findings below still hold at 288 (the clipped buttons start past x=289 in iframe coordinates); exact numbers are for the 305 px viewport.
- READ from source only: reduced motion, keyboard/tab order, ARIA names, dialog behaviour. The files are static, so there is no real JS behaviour to test.
- NOT verified: a real phone or screen reader (VoiceOver/TalkBack/NVDA), real thumb reach (positions are computed from layout, not from a person), 200% text size, axe-core, desktop widths below 1280, dark mode, forced-colors, landscape, safe-area insets.

## Findings shared by all three variants

| Sev | File(s) | Finding | Evidence |
|---|---|---|---|
| [MAJOR] | all six (line 19 of each) | Broken CSS selector: `.ib:focus-visible,.chip:focus-visible,.btn:focus-visible,` is followed directly by `.slot{height:0}`, so the focus rule never got a body and its selector list merged into `.slot`'s rule. Effect: no authored focus style exists for buttons/chips (UA default outline only), and a focused `.ib` (Filter, More, Prev/Next, Close) collapses to `height:0`. | Measured: `.ib` height 44 -> 2 on `focus()` with `:focus-visible` true, in v1-mobile, v2-mobile, v3-desktop. `.chip`/`.btn` stay 44 because `min-height` wins. Fix it in R2 or every focus screenshot will mislead. |
| [MAJOR] | v1/v2/v3 mobile + desktop | Visual focus order puts the action controls after the whole list in V2/V3 (tray/`tfoot` follow the `<ul>`), and each of the 20 rows contributes a Tab stop (the `a.title`). A keyboard or switch user must Tab through up to 20 links to reach Approve. No roving tabindex, no skip link, no `j/k` wiring is drawn; the desktop hint says `a/d` but "final map decided in R4". | DOM order read from source. In V1 the expanded row's buttons are adjacent to its link (good), but the same 20-stop traversal applies between rows. |
| [MAJOR] | v1/v2/v3 mobile | Approve is a one-tap, no-confirm control on items like `rm -rf node_modules/.cache web-app/dist` (Critical) and `git push --force-with-lease`. P6 and UX-13 define Undo only for Skip; there is no Undo/confirm drawn for Approve/Deny. | Source. Decide in R2/R3: Undo snackbar for Approve/Deny, or confirm for Critical. |
| [MINOR] | all | Non-text contrast: unselected chip and `.ib` borders use `--line` `#c4cad3`: 1.65:1 on white, 1.54:1 on `#f6f7f9`. WCAG 1.4.11 wants 3:1 for a component boundary when the boundary is what identifies it. The labels carry meaning, so this is a polish item, not a blocker. | Computed. |
| [MINOR] | all | Selected-row state: tint `#e8efff` vs white is 1.15:1; the 4 px inset bar `#1d4ed8` on the tint is 5.82:1 so the state is perceivable. But `aria-current="true"` is only on row 1's link and nothing else says which row the tray/footer acts on. The tray's name is the generic "Actions for the selected item". | Source/computed. Name the item in the toolbar label or a live region. |
| [MINOR] | all | Row title link: the `a.title` box is 146x20 px; the 44 px target is its `::after` (`position:absolute; inset:0`) covering the row. That works for pointers (rows are 64+ px, V1 expanded 143.5, V2 90.5), but an automated target-size check (axe, WCAG 2.2 2.5.8, 24 px) measures the element box, so it may flag it. UNVERIFIED: I did not run axe, and the repo's axe tag set is unknown. | Measured 146x20. |
| [MINOR] | all | The `.acts` block is a `<div>` inside `<span class="body">` (invalid nesting), and the `::after` overlay makes row text unselectable. No nested interactive elements: the link and buttons are siblings and `.acts` is `z-index:1`, so buttons win hit-testing. The gap between buttons does not trigger the row link (dead zone, which is good). | Source plus measured positions. |
| [MINOR] | all | Reduced motion: the `prefers-reduced-motion` block is correct but trivially so; the only motion defined is a 0.15 s background transition on `.row`. Row expansion, tray appearance, sheet/modal open, auto-advance and the lane-chip fade have no motion spec. UX-33 needs one for R2. Not emulated, read from source. | Source. |
| [NIT] | all | Lane chips show "All 14" while the list aria-label says "20 items" (14 need-you plus 6 informational). Glyph letters: `D` for "Complete", `I` for Idle and `!` for Stuck are easy to confuse; Stuck and Error share the same double red border and differ only by the (aria-hidden) letter, so the visible reason word is the real discriminator. | Source. |
| [OK] | all | Text contrast: every text pair passes 4.5:1 (see table below). Severity never relies on colour: `▲▲ Critical`, `▲ High`, `■ Medium`, `● Low`, `? Severity not recorded` are text plus shape; kind is a letter plus a text label ("Approval"). Row link has a good accessible name ("Approval, High, 14m in queue, Rework queue strip") and the visible text is contained in it (WCAG 2.5.3). | Computed below. |

Contrast table (computed):

| Pair | Ratio |
|---|---|
| `--fg` #14171c on `--bg` | 16.76 |
| `--mut` #4a5360 on white / bg / selected tint | 7.79 / 7.26 / 6.76 |
| `#222` ask text on white / tint | 15.91 / 13.81 |
| `--warn` #8a3b00 ("needs AskSnippet") on white / tint | 7.76 / 6.73 |
| Critical/deny #8b0000 on white / tint | 10.01 / 8.69 |
| White on `--pri` #1d4ed8 (Approve, pressed chip) | 6.70 |
| `--pri` on white (BottomNav active) | 6.70 |
| Terminal text #9fb0c8 on #101521 | 8.27 |
| Ask `pre` #e8edf6 on #101521 | 15.53 |
| Focus ring #0b3bbd on white / tint | 8.84 / 7.67 |
| Glyph borders approval / question / stuck / idle / plan (non-text) | 9.47 / 8.98 / 8.15 / 7.79 / 7.52 |
| Chip/.ib border #c4cad3 on white (non-text) | 1.65 (fails 3:1) |

## V1: one strip + lane chips, inline actions on the focused row, modal detail

| Sev | Criterion | Finding | Evidence |
|---|---|---|---|
| [BLOCKER] | 3 reflow | At 320 the inline action row overflows the phone and `overflow:hidden` clips it: Skip (66 px wide, starts x=276) is almost entirely past the phone edge (~289). Skip is a core action, and there is no horizontal scroll to reach it. Fails UX-32. | 320 iframe: `BUTTON.btn L276 R341 w66` flagged; `.acts` has Deny 72 + 20 gap + Approve 96 + Skip 66 + 3x8 gaps, in a body that has 390 - 24 - 54 = ~312 px at 390 and ~228 at 320. |
| [MAJOR] | 2 thumb reach | Primary action is in the top third. Approve occupies y ~187-231 of 844 (22-27% down), the hardest zone for a one-handed thumb, and it moves with the focused row as the operator steps. This contradicts H4 / S7 ("primary action in the bottom third"). | Measured: first-row Approve top 204 / bottom 248 in page coordinates, minus 17 px stage offset. |
| [MINOR] | 2 mis-tap | Deny and Approve are 35.7 px apart (20 px spacer + 2x8 flex gap), good. Approve and Skip are only 8.7 px apart. | Measured: Deny R=172.3, Approve L=208; Approve R=304.3, Skip L=313. |
| [OK] | 1 targets | All buttons 44 px high (Deny 72x44, Approve 96x44, Skip 66x44, Filter 70x44, More 44x44), chips 44 px high (widths 73/103/109/75/83/86/110), BottomNav links 78x64. Rows >= 64 px (collapsed 90.5, expanded 143.5). | Measured. |
| [MINOR] | 1 / content | Chips: only about four of seven are visible at 390 (lanes scroll 691 vs 388 visible); Stuck, Other and Working depend on the fade mask, which is the only scroll cue (UX-32 says the scroll must be signalled). | Measured. |
| [MINOR] | 5 a11y | Lane chips are `aria-pressed` toggle buttons in a `role=group` (fine), but "Working 4 >" is a navigation chip styled as a toggle (dashed). Desktop detail is a `role=dialog aria-modal`; focus trap and focus return on close can't be judged in a static file. | Source. |

## V2: strip only, lane picker, bottom action tray above BottomNav

| Sev | Criterion | Finding | Evidence |
|---|---|---|---|
| [MAJOR] | 3 reflow | At 320 the tray overflows: the Next chevron (44 px, starts x=295) lies fully outside the phone, so stepping forward is unreachable. Approve/Skip stay inside. Fails UX-32 for the stepping control. | 320 iframe: `BUTTON.btn nav L295 R339 w44`. |
| [MAJOR] | 4 / content | At 390 the strip's "need you · oldest 31m" is truncated to 68 of 135 px (ellipsis) once the "All 14" picker is added, so the oldest-age signal is lost and there is no spare room for the H8 status slot. At <= 360 px the media query hides it entirely. | Measured: `.old` client 68, scroll 135. |
| [MAJOR] | 6 / H6 | The tray is not reason-aware: it always shows Deny / Approve / Skip. For Question, Plan review, Owner action, Stuck, Idle and Complete rows the correct action is Answer / Open in backlog / Nudge / Commit etc. Only row 1 (an approval) is drawn, so "acts or deep-links explicitly" is not demonstrated. | Source. |
| [MINOR] | 2 thumb reach | Approve sits in the bottom third: y ~717-761 of 844, x ~173-268 of 390 (centre-right); Deny at the left (x ~77-146), prev/next at the screen edges. Good for a right thumb; a left thumb reaches Deny easily and Approve across the middle. Reach was computed from layout, not tested. | Measured: tray buttons at top 734 (page coords). |
| [MINOR] | 2 mis-tap | Deny to Approve 27.7 px (12 px spacer + 2x8 gap). Approve to Skip 8.6 px, Skip to Next 8 px: a slip from Skip lands on Next and silently moves on. | Measured: Deny R=162.3, Approve L=190; Approve R=285.4, Skip L=294; Skip R=362, Next L=370. |
| [OK] | 1 targets | Tray buttons 44 px high (Deny 68x44, Approve 95x44, Skip 68x44, Prev/Next 44x44); strip buttons 44; rows 90.5; tray 64 px above a 72 px BottomNav. | Measured. |
| [MINOR] | 5 | The persistent bottom stack (tray 64 + BottomNav 72 = 136) leaves a 656 px list viewport (V1: 676 minus the expanded row). With the on-screen keyboard open (question answering) this stack will compete with the Send button; UX §S7 expects `visualViewport` handling that the mock does not show. | Computed from CSS. |

## V3: desktop master-detail; phone list -> full-screen detail with the V2 tray

| Sev | Criterion | Finding | Evidence |
|---|---|---|---|
| [BLOCKER] | 1/2/3 mobile | `v3-mobile.html` is structurally broken: the tray and BottomNav end up outside `.phone`/`.app` (an extra closing `</div>` after the terminal block), so they are positioned against the page, not the phone. In a 900 px window the tray starts at x=8 and spans the page (Deny 210 px, Approve 308 px wide); at 460 px the Next chevron is cut off at the right edge. Its measurement script is also missing, so it prints no chrome numbers. Thumb-reach and 320 results for V3 phone cannot be trusted until it is fixed. | Measured in 900/460 px windows (tray left 8, bnav width 177 per link at 885 px); screenshot shows tray overflowing the phone frame. |
| [MAJOR] | 3 reflow | At 320: page scrollWidth 378 vs 305, Next chevron R=322. Not a true layout verdict (see the BLOCKER above). Desktop V3 detail pane is a fixed 640 px beside a list capped at 520 px; at a 320 viewport the detail overflows (R=499). Desktop narrower than ~1100 px was not rendered. | 320 iframe measurements. |
| [MAJOR] | 6 / content | V3 mobile draws only the detail, not the list -> detail step it claims. The phone shows the strip (52) plus a second header row (52): 104 px of chrome in the detail view, before the ask panel, on a screen whose purpose is the ask. | Measured structure: `.strip` 52 + `.dh` min-height 52. |
| [MINOR] | desktop | Row actions (Deny / Approve / Skip) and the detail pane's own Deny / Approve / Skip are visible at once for the same item: two "Approve" buttons with the same name on one screen. Pick one location. The "x" close button in a non-modal pane has no defined meaning. Blank gap (about 47 px) to the right of the 640 px pane at 1280 wide. | Screenshot of `v3-desktop.html`. |
| [OK] | 1 targets (desktop) | Same 44 px buttons; header icon buttons 44x44. | Measured. |

## Hypotheses

| ID | Verdict | Evidence and caveats |
|---|---|---|
| H1 (<= 25% top chrome, first row and action above the fold) | CONFIRMED on the static mocks for V1 and V2; not yet on the live app | V1 chrome 96 px (11.4%), first row top 96, Approve bottom ~231 (above the fold). V2 chrome 52 px (6.2%), action in the always-visible tray at y ~717-761. Budget 211. Both include none of: status slot, safe-area, real `--header-height` subtraction (measurements.md s3; Story 2.1 Task 2.1a is not measured). The hypothesis says "strip plus lane chips": V2 hides the chips, so it passes by testing something smaller. Totals including the BottomNav: V1 96+72 = 168 px, V2 52+136 = 188 px. |
| H6 (folding cards into lanes, no item type lost) | NOT CONFIRMED (partly supported) | All reason types appear in one list (Approval, Question, Plan review, Owner action, Stuck, Error, Idle, Complete, Uncommitted), so off-page sections are gone. But only an approval row is shown actionable; plan/owner rows say they would read "Open in backlog" in a note that is not drawn; V2/V3's tray is reason-blind; lane "Plan 2" appears to carry both plan-review and owner-action items, which is a label risk. Test in R2 with one expanded row per reason type. |
| H7 (desktop master-detail beats modal) | NOT DECIDABLE from R1; leans yes at 1280 | At 1280 the list stays visible beside the ask panel and terminal, and stepping needs no re-open (V1 needs Enter plus Esc). Untested: the stated refutation (split cost at 900-1100 px). The mock sets a 520 px list and a 640 px pane, which cannot both fit under about 1160 px of content width plus the 64 px drawer. Also the duplicated action buttons need resolving. |
| H8 (one status slot is enough) | NOT TESTED in R1 (scheduled R3) | No variant draws a status slot or an edge state. Two warnings: (a) V2's strip has already lost the "oldest" text at 390, so a slot needs a layout decision; (b) every desktop mock puts a second status chip ("Last snapshot, syncing... read-only until live") in the terminal region, which already contradicts "one slot". |

## Recommendation (for the owner)

Prefer V3 on desktop with the V2 phone behaviour (the "V3 desktop + V2 phone" option), with these conditions:

1. Phone: V2's bottom tray puts Approve in the bottom third (about 717-761 of 844) while V1's inline Approve sits at 187-231 and travels with the row. That is the main reason V1 loses. V2's costs (hidden lanes, truncated oldest-age text, reason-blind tray, clipped Next at 320) are fixable in R2; V1's top-third Approve is structural.
2. Desktop: V3's list-stays-visible pane is the better stepping model, but only the 1280 case is shown. Keep it provisional until a 900-1100 px frame exists; keep V1's modal as the fallback if the pane cannot be kept at least about 420 px.
3. If the owner wants the lanes visible (H6) while keeping the tray, test V1's 44 px chip row on top of V2's tray in R2: total top chrome would be 96 px (11.4%), still far under the 211 px budget.
4. The default by the stop rule is V1. I would override that default: V1 has a reflow BLOCKER (Skip clipped) and an out-of-reach primary action.

## Must fix in R2

1. [BLOCKER] V3 mobile markup: close the tray and BottomNav inside `.phone`; add the measuring script; draw the list screen and the list-to-detail step. (`v3-mobile.html`)
2. [BLOCKER] 320 px reflow: V1's Skip clipped; V2/V3's Next clipped. Allow the action row to wrap or switch to icon-only prev/next, then re-verify in a true 320 px viewport and with 200% text. (`v1-mobile.html`, `v2-mobile.html`, `v3-mobile.html`)
3. [MAJOR] Fix the broken `.focus-visible` selector (line 19 of every file) and author a real, 3:1, non-colour-only focus ring for `.ib`, `.chip`, `.btn`; verify the `.ib` no longer collapses to 2 px.
4. [MAJOR] Keyboard model: roving tabindex in the list, tray reachable in one Tab from the list, `j/k` and approve/deny keys decided and drawn, focus return after the dialog or step; name the selected item in the tray's accessible label.
5. [MAJOR] Reason-aware actions: draw one selected row per reason type (Question answer, Plan/Owner "Open in backlog", Stuck nudge, Idle/Complete) so H6 can be judged.
6. [MAJOR] Approve/Deny safety: show the Undo snackbar for Approve/Deny and a Critical-severity guard (P6, UX-13 only cover Skip).
7. [MAJOR] Strip content at 390: restore the "oldest" text or decide to drop it; reserve a place for the single status slot (H8) and show the offline, stale and new states.
8. [MINOR] Bump approve-skip and skip-next gaps to at least 16 px; consider moving Skip away from the Next chevron.
9. [MINOR] Raise chip/`.ib` border contrast to 3:1 (for example `#7a8494` on white is about 3.7:1) or give the controls a filled background that meets it.
10. [MINOR] Decide on one set of actions in V3 desktop (row or pane, not both); define what the pane's close button does; render 900, 1024 and 1100 px frames.
11. [MINOR] Write a motion spec (row expand, tray, sheet, modal, auto-advance) with the reduced-motion replacement; run axe on the R2 mockups, in particular `target-size` for the row link (146x20 box with a 44 px `::after`).
12. [NIT] Fix the `div`-in-`span` nesting, make "All 14" and the list count agree (or label informational rows), and disambiguate the `D`/`I`/`!` glyphs.

## Round 2 fixes (V2 and V3 only; V1 untouched)

Files regenerated: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html`. Verified by rendering in headless Chrome (320, 390 phone; 900, 1024, 1280 desktop) and measuring with script (all buttons, chips and icon buttons >= 44 px; nothing past its frame; tray inside frame; tray gaps 16 px; focus outline 3 px `#0b3bbd` present, `.ib` stays 44 px on focus). Not verified: screen reader, real device, 200% text, axe-core.

| Must-fix item | Fix |
|---|---|
| 1 V3 mobile structure | Rewritten: list screen and detail screen drawn side by side, tray and BottomNav inside each `.phone`; detail header is one 56 px row (was 104 px); terminal region shows the read-only snapshot with its own "syncing" label. |
| 2 320 px reflow | Phone is a true 320 px frame; tray holds 3 actions with 16 px gaps; prev/next chevrons hide at <= 360 px in V2 (rows are tappable, actions auto-advance) and live in the V3 detail header. Strip degrades by container width: "Review" title hides below 440 px, "oldest" text shortens to "31m old" then hides at <= 360 px, Filter loses its label. Count never lost. |
| 3 Focus CSS bug | Selector list closed properly; 3 px ring, `outline-offset:2px` on `.ib/.chip/.btn/.bnav a`; row ring via `:has(.title:focus-visible)`. |
| 4 Keyboard | Roving tabindex (one Tab stop in the list), j/k and arrows, Enter opens, a/d on Approval rows, Esc closes sheet/snackbar; toolbar and buttons carry the target name in `aria-label`. |
| 5 Reason-aware actions | Tray/dock/pane rebuild per kind: Approval Deny/Approve/Skip; Question Answer; Plan/Owner Open (in backlog); Stuck Nudge; Error/Idle Open; Complete/Uncommitted Commit; informational rows say Dismiss. Try `?sel=4,6,8,10,11,13`. |
| 6 Approve/Deny safety | Snackbar with Undo (6 s) after Approve/Deny/Skip; Critical rows need a second "Confirm" tap (`?sel=3`). |
| 7 Strip at 390 and status slot | One `role=status` slot in the strip: normal "31m old"; `?state=offline`, `stale`, `new` replace it. Terminal's own snapshot label is a different thing (terminal state, not queue state). |
| 8 Mis-tap gaps | All tray gaps are 16 px (was 8). |
| 9 Border contrast | Chip/`.ib` borders `#7a8494` (3.7:1); row dividers kept light. |
| 10 V3 desktop | Actions only in the pane; x closes the pane (list goes full width); pane is `clamp(420px, 52%, 640px)`; under 960 px it becomes an overlay. 900, 1024, 1280 rendered. |
| 11 Motion | Spec in each page note; reduced motion removes all animation/transition. axe not run. |
| 12 Nesting / counts / glyphs | `.body` is a div (no div-in-span); lane chips and list count both 20 (14 need you + 6 informational, stated); letter glyphs removed. |

Owner-reported subtle issues: V3 mobile terminal now drawn; V2 mobile strip no longer truncates to "need yo..."; "Severity not recorded" is omitted when absent (accessible name omits it too); the A/?/P badge and the kind word are merged into one bordered kind label; V2 target row has a 6 px bar, 2 px ring and underlined title, and a "Acting on: <title>" chip floats above the tray (tray stays 56 px); bottom chrome is 56 + 64 = 120 px (was 136), and 64 px when no row is selected (`?sel=none`, tray hidden). Trade-off: one extra tap to select before acting, in exchange for 56 px more list; the chip overlaps the bottom row's text slightly.

Open: plan/owner "Open in backlog" behaviour, real-device thumb reach, and whether lanes should replace the picker on phones remain owner/R3 calls.

## Round 3 fixes

All 42 findings in `review-round3.md` (1 BLOCKER, 13 MAJOR, 17 MINOR, 11 NIT) were applied to `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` (regenerated from one shared source, so the four stay consistent). Every state is reachable by a link in the "State index" under each page's notes (`?state=`, `?ui=`, `?term=`, `?theme=dark`, `?sel=`).

| Finding | Fix |
|---|---|
| B1 offline enabled | Offline and "stale 6m" set `disabled` + `aria-disabled` on Approve, Deny, Answer, Nudge, Commit; tray/dock line reads "Needs connection"; band has Retry (restores). Skip, Prev, Next stay. Stale 2m stays enabled with "Data 2m old" (threshold 5 min is a proposal for R3 sign-off). |
| M1 modal | v2-desktop modal: focus moves to the close button, siblings `inert`, Esc and close `<button>` return focus to the originating row, hash cleaned, actions wired to the selected row. |
| M2 200% zoom | Strip and tray wrap below 260 px, BottomNav collapses to Review + More, tray buttons `min-width:max-content`. 195 and 160 px: no horizontal overflow, all targets 44 px or more. |
| M3 oldest age | Count and oldest age always in the strip ("14 need you 31m"; "oldest" label from 441 px). Status states moved to a band under the strip so they never displace it. |
| M4 "Acting on" chip | Removed as an overlay. The target line is part of the tray (22 px, in flow); V3 detail has no target line (header names the item). |
| M5 status slot | Band is a real `<button>`: "Offline. Retry", "Showing data from 2m ago. Retry", "3 new, tap to show" (accept reveals three rows, counts update, live announcement); accessible name matches text. |
| M6 desktop feedback/Undo | Toast with working Undo on desktop and mobile (restores the row and selection, `z` shortcut); live announcement "Approved: X. N remaining." |
| M7 preloaded terminals | Five states with one copy set ("Live", "Snapshot, going live", "Connecting...", "Terminal unavailable" + Retry, "Session ended"), `role=status` pill, labelled terminal region, "Next ready/loading" text and a filled/hollow dot on the chevrons; V2 mobile detail frame added; terminal transcript now generated per item so it matches the ask. |
| M8 missing states | Loading skeleton, All clear, never had items, hidden by filter, first-load failure, resolved elsewhere (toast), already handled, action failed, terminal states, Skip all confirm, filter/sort sheet, overflow menu, desktop shortcut help. |
| M9 landscape | 844x390: BottomNav becomes a left rail, tray is one row, frame is `100dvh`. |
| M10 lane sheet | Done button, `aria-modal`, focus to the pressed option and back to the picker, filtering works, picker text and `aria-pressed` update, Working separated and de-emphasised. |
| M11 severity | Muted "? No severity" token (full "Severity not recorded" in the name and detail); `ux.md` UX-9 amended with a one-line rationale. |
| M12 Open in backlog | Visible "Open in backlog" with an external-link glyph; "Open session" for Error and Idle. |
| M13 desktop nav | Real links and a Help button with labels, titles and `aria-keyshortcuts`; V3 gets a key-hint bar with a Shortcuts button. |
| m1 | Keyboard focus is a dashed outline inside the solid selection ring. |
| m2 | Fixed 90 px rows (placeholder tag moved to the meta line, ask clamps at 2 lines). |
| m3 | V3 tray has Prev/Next; header keeps back and position. |
| m4 | Confirm auto-reverts after 4 s or on Esc/selection change, is navy (not Deny red), announced in the target line and live region. |
| m5 | V3 pane under 960 px is a modal overlay (scrim, focus move, Esc, list inert) and starts closed. |
| m6 | Lane chips fade at the clipped edge when they overflow (verified 640: true; 900 and 1280: false). |
| m7 | Auto-advance is a toggle with `aria-pressed`, visible "Auto-advance" ("Auto" under 1041 px) and a check glyph. |
| m8 | Picker name "All 20, change lane", `aria-expanded` maintained. |
| m9 | Row links have `aria-describedby` pointing at the ask line. |
| m10 | Tray and dock are `role="group"`, not toolbar. |
| m11 | Terminal is `role="region"` with a label; detail body is a labelled region. |
| m12 | `<main>` wraps each page; frames labelled groups; BottomNav labels unique per frame. |
| m13 | `viewport-fit=cover`, safe-area padding, `prefers-color-scheme` dark tokens (plus `?theme=dark`), forced-colors rules. |
| m14 | Filter sheet, overflow menu (arrow keys, Esc, focus return), Skip all confirm are real. |
| m15 | One verb rule stated in the notes: Dismiss for informational items, Skip for items that need you. |
| m16 | Prev/Next chevrons stay at every width (44 px icon buttons). |
| m17 | BottomNav `aria-label` "Review N need you"; position reads "1 of 20 in All". |
| n1-n11 | "31 min" durations, one age format ("14m", "oldest 31m"), lane renamed Approval and Other has a tooltip and sub-label, type scale 12/14/16, strip heading kept as a visually hidden h3 (noted), sheet title 16 px, Plan/Owner titles no longer repeat the kind, desktop age sits next to the title and the body is max 760 px, Filter badge has a title, SVG chevrons, frame labels are h2. |

Also fixed while verifying: oldest need-you age contradiction (a 45m Stuck row made "31m" wrong; the row is now 28m); a click handler bug where tray buttons were treated as Prev/Next; focus restoration after the action bar re-renders.

Deliberately declined or unverified: none declined. Not verified in a browser: forced-colors rules and `env(safe-area-inset-*)` (written, no emulation available), real device reach, screen reader output. The stale threshold (5 min) and the "accept 3 new reveals three rows" behaviour are mock decisions for R3 sign-off. axe `target-size` (WCAG 2.2) flags the overflow-menu popover when it overlaps chips or a chevron (3 variants, `?ui=more` at 900 and 1024 px); it is a transient overlap, accepted.

## Round 4 fixes

All 35 findings in `review-round4.md` (0 BLOCKER, 11 MAJOR, 16 MINOR, 8 NIT) were applied to the four files (regenerated from one shared source, so V2 and V3, mobile and desktop, behave the same). The mock is now stateful: filters, search, sort, lane and removed rows drive one shared state, so counts, chips, picker, list and panels cannot disagree.

| Finding | Fix |
|---|---|
| M1 Working chip 1.16:1 | `.chip.work[aria-pressed=true]` takes the on-primary colour and a solid border; axe `color-contrast` is clean in `?lane=working`, light and dark, at 1280. |
| M2 Critical double tap | Approve turns into Cancel and Confirm (Confirm in a different place from Approve, Cancel beside it). Confirm ignores input for 0.5 s after arming (verified: two clicks 30 ms apart leave the row unapproved), and the 4 s auto-revert is gone: it stays armed until Cancel, Esc or a change of selection. Focus lands on Confirm, returns to Approve on cancel. |
| M3 Undo semantics | Approve, Deny and Answer are final: the toast reads "Approval sent: X. 13 remaining." with Close, not Undo; `z` does nothing for them. Skip, Dismiss and Skip all keep a 6 s Undo that really restores. Help and notes say so. `ux.md` UX-13 amended. |
| M4 Uncommitted | One class: needs-you (it carries a Commit action). Strip 14 and chips unchanged; the verb is Skip, not Dismiss; Skip all and the filter sheet say "Idle and Complete" (6, matches the button); "Other 7" is a lane, not a class. Row note reads "Needs you: commit it, or skip." |
| M5 filter and sort | The sheet is real: Hide informational, This workspace only, High and Critical only, Has an open PR, Diverged only, Search and two sorts all drive the list and every count. Default is no filters (badge hidden, label "Filter") and "Oldest first" with the list ordered by age (31m is row 1). |
| M6 empty and filtered | Chips, picker, BottomNav and strip read 0 in empty and filtered; filtered says "Filters hide all 20 items" with the badge at 3; the V3 pane closes and the detail frames and trays show "No item selected" with no actions; empty has no filter badge; loading and error show a dash. |
| M7 V3 disabled reasons | A reason line now sits in the V3 tray (mobile) and the pane or modal (desktop) and in the V2 detail tray, and every disabled button has `aria-describedby` to it (verified in all four files: "Needs connection", "Needs fresh data", "Session ended", "Already handled elsewhere"). |
| M8 terminal progression | One vocabulary: dot = pill (filled Live, half Snapshot, hollow Loading, diamond Unavailable), accessible name "Next item, terminal live". Stepping to a neighbour arrives Live and starts loading the one beyond it; an item not preloaded shows Snapshot then Live; the thead reads "Next Live · Previous Live"; `?next=loading` and `?next=failed` show on the dot. |
| M9 ended session | `?term=ended` disables Approve, Deny, Answer and Nudge with the reason "Session ended"; Skip and Open session stay. |
| M10 answer flow | New answer sheet in both variants and all four files (`?ui=answer`, `?ui=answerkb`): question as title, options as 48 px radios, "Other" reveals a 16 px textarea, Send (48 px) is pinned above a simulated keyboard (`min(300px,40vh)`), disabled until valid, final on send ("Answer sent"), Esc/Cancel return focus. `visualViewport` itself is not mocked (simulated keyboard only). |
| M11 200% zoom | At <= 260 px container width the BottomNav is hidden (Sessions, Backlog and Rules move into the More menu), the tray is two compact rows, the detail header is one row with an icon-only Back, the target line shows only for warnings. Chrome at 195x422 is about 50% (was about 73%). |
| m1 | Skip-all item is one text span, "Skip all informational (6)". |
| m2 | Filter sheet focus goes to the dialog title, not the first pressed option. |
| m3 | `?snack=1` performs a real Skip (row gone, 13 remaining, Undo); V3 list frame has a toast dock; `?state=handled` disables Approve/Deny with the reason and removes the row after 5 s. |
| m4 | "Recent" is now "Dismiss" (a recent list is not mocked; UX-17 note below). |
| m5 | After acting, selection moves to the neighbouring row (no jump to row 1). |
| m6 | Stepping and selecting give one debounced announcement ("Item 5 of 20: ..."); accepting "3 new" focuses the current row. |
| m7 | Loading has a visually hidden status and a live announcement. |
| m8 | At <= 440 px the age reads "31m old". |
| m9 | Skip and Dismiss are disabled offline and at 6 min stale, with the reason (decision below). |
| m10 | Prev/Next are 16 px from Deny and Skip above 360 px (12 px at 360 and below). |
| m11 | Landscape: unchanged, accepted for R1; the terminal height is an R3 layout question. |
| m12 | Working lane shows a read-only list of four sessions with Open session links and Back to All. |
| m13 | Desktop filter is a popover anchored under the strip with the same controls as the sheet (search, three scope toggles, PR, diverged, sort). Reason, program, tag and grouping from ux.md S3 are not mocked (declined: no sample data to make them work). |
| m14 | Strip, tray and sheets pad for top, right, left and bottom safe-area insets (code-read, not emulated). |
| m15 | Help lists the real rules (a/d Approval rows only, z only undoes skips) and no longer carries the draft line. |
| m16 | The desktop toggle reads "Auto-advance" down to 721 px, "Auto" only below. |
| n1 | Error panel spacing matches the others; the destination reads "Go to sessions" everywhere. |
| n2 | The ask `pre` has a 1 px border so it separates from the card in dark mode. |
| n3 | Readiness dot is 9 px in the corner, clear of the chevron. |
| n4 | Toast timer pauses on hover and focus. |
| n5 | Not a mock defect (production supplies the h1); no change. |
| n6 | `--line` darkened to `#737d8d` (3.29:1 on the selected tint). |
| n7 | Page-chrome links are 44 px tall. |
| n8 | Resolved by M5 (age order). |

### Decisions for the owner (overturn any of these)

1. **No Undo for Approve, Deny and Answer.** They are sent to the agent at once and cannot be recalled. Alternative: hold the decision for the Undo window and show "Approving in 6 s". Chosen because it never promises a reversal the system cannot do.
2. **Uncommitted is a "needs you" item.** It has a Commit action, so the count stays 14 and the verb is Skip. Alternative: informational (13 need you, 7 informational, Dismiss).
3. **Critical confirm.** Cancel and Confirm replace Approve (Confirm in a different place), with a 0.5 s guard and no timeout. Alternative: a second tap in the same place after a longer delay. Refined in round 5 (M1): only a tap or Enter on Confirm sends a Critical approval (`a`, `d`, `s` do nothing while armed), and the 0.5 s guard is joined by a 0.4 s settle after any write and a key-repeat ignore (see Round 5 fixes).
4. **Skip and Dismiss are queue writes**, so they are disabled offline and when data is 5 min or more stale (Prev and Next stay). Alternative: allow a device-local hide with Undo.
5. **Ended sessions** disable Approve, Deny, Answer and Nudge; Skip and Open session stay.
6. **At 200% zoom** the BottomNav is hidden and its destinations move into More.
7. **Answer is final** (no Undo), like Approve and Deny.
8. **Auto-advance** is a visual toggle only in the mock (its effect is described, not simulated).

## Round 5 fixes

All 17 findings in `review-round5.md` (0 BLOCKER, 4 MAJOR, 6 MINOR, 7 NIT) were applied through the shared generator, so all four files (V2 and V3, mobile and desktop) behave the same. Checked by scripted events and measurement in a headless browser (see Verification below).

| Finding | Fix |
|---|---|
| M1 rapid input approves unseen items | Key repeat is ignored for `a`, `d`, `s` and for held Enter or Space on a tray, pane or toast button. After any approve, deny, skip or answer the write buttons ignore input for 0.4 s (they look dimmed and carry `aria-disabled`, focus is kept). While a Critical approval is armed, `a`, `d`, `s` do nothing, so only a tap or Enter on Confirm sends it; a held `a` can no longer reach or confirm the Critical item. Two skips inside the Undo window now share one Undo ("Skipped 2 items", Undo restores both) instead of losing the first. **Decision 3 refined** (recorded above): the guard on the tap path stays 0.5 s; the keyboard path and double taps on ordinary items now have the settle and repeat rules. |
| M2 emptied lane says "All clear" | When the active lane is empty but the queue is not, the panel reads "No plan items. 12 need you in other lanes." with a primary "Show all" (focus moves to it); "All clear / Show working" is kept for a truly empty queue. |
| M3 ask line clipped | `.l3` is a fixed 36 px box (18 px line height, `flex:none`) and the row is 96 px (100 at 260 px and below, 80 in landscape), so two lines and descenders fit; a third line ends in an ellipsis. Measured at 195, 320, 360, 375, 390: 0 clipped lines. |
| M4 axe label-content-name-mismatch | The band button has no `aria-label` (its visible text is its name) and a space between its spans; axe is clean in offline, stale, stalelong and new, both themes. |
| m1 bare count at <= 360 | "need you" stays; the age shows as "· 31m" (accessible name still "oldest 31m"); at 375 and above it reads "31m old". |
| m2 actfail reason | "Approve didn't send. Retry or skip." now appears in the target or reason line of the detail frame, tray, pane or dock, as well as on the row. |
| m3 two vocabularies | Dots, chevron names and the thead use "Connecting" (was "Loading"); the note says they share state names and the pill adds detail. |
| m4 V2 dock narrow | Below 760 px the dock wraps: the target line keeps a full row, buttons wrap under it (no clipping at 760, 640, 420). At <= 520 px the desktop strip drops its title and "Filter" label so Filter and More stay inside the frame. |
| m5 nav badge follows a filter | The BottomNav badge always shows the unfiltered need-you count; the strip, chips, picker and list stay filtered (page note says so). This changes the earlier "every count obeys the filter" wording only for the badge. |
| m6 double announcement | The toast is no longer a live region; `#live` is the single announcer. |
| n1 | "Open terminal" is removed from the V3 pane and V2 modal (the terminal is already visible there); V2 keeps "Details" in the dock for opening the modal. |
| n2 | The terminal-state gallery is `inert` (no tab stops, no live Retry). |
| n3 | Both desktop hint bars read the same: "j/k move · Enter opens detail · a/d approve/deny · s skip · z undo · ? help". |
| n4 | The list scrolls only as far as needed to reveal the selected row (no centring), and not at all for `?sel=none`; mobile defaults to scrollTop 0 so the oldest rows are visible. |
| n5 | A `wbr` follows every `/` in the ask and terminal text and wrapping is `break-word`, so paths break at separators and the bullet no longer sits alone. |
| n6 | `decision.md` wording corrected ("All 20" picker; V3 phone has no tray on the list). |
| n7 | `.desk` min-height 520 -> 380 px so the dock stays above the fold at 640x450. |

### Verification (round 5, scripted)

- M1 repro: three rapid clicks on Approve approve one item in all four files (title Rework -> Add flags, then unchanged); after 600 ms the next approval is accepted. Held `a` (repeat events, even 1.5 s later) approves nothing extra. Critical: `a` arms, repeated `a` leaves it armed, Confirm tap after the guard sends it. Held Enter repeat is default-prevented, first Enter is not.
- M2: `?lane=plan`, two skips: panel text and Show all verified in all four files; Show all restores 18 rows.
- axe-core, wcag2a/aa/2.1/2.2 and best-practice, no `region`: 256 frames (4 files x 32 params x 2 themes, 390 and 1280) plus 260 frames (5 params x 2 themes, phone 160-430, desktop 420-1440): zero violations except `page-has-heading-one`, an artifact of the `solo` test mode that hides the page header. Zero JS errors (injected error hook). No horizontal overflow at any width. No interactive control under 44x44 at 160-390 phone and 420-1280 desktop.
- Not re-verified in a real browser: forced-colors, reduced motion, safe-area insets, screen reader behaviour of the single announcer (m6, INFERRED).

### Declined or unverified

- Declined: m13's reason, program, tag and grouping controls; m11 landscape tuning (R3); n5 (production h1).
- Not verified: forced-colors, `prefers-reduced-motion`, real safe-area insets, the real iOS keyboard and `visualViewport`, real device touch. axe `target-size` flags the Working chip at 900 px only while the overflow menu is open on top of it (the menu is meant to overlap).
- `decision.md` still reads "Owner pick: PENDING".

## Round 6 fixes

Source: `review-round6.md` (0 BLOCKER, 6 MAJOR, 12 MINOR, 9 NIT). All findings resolved or declined below. Root cause across rounds 3 to 6 was ad-hoc focus and state handling in the prototype JS, so four central mechanisms replaced the per-finding patches:

1. **Focus manager** (`capLoc`/`restoreLoc`/`fallbackEl`/`settle`, wrapped around every click and key handler and the end of `render()`): focus is captured before any re-render and restored to the same control, else to its neighbour (never a write action for a nav button), else to the top overlay's first control, the current row, the panel button, the lane picker or More. A fallback also opens the 0.4 s write guard. Focus never lands on `body`.
2. **Armed-Critical reset** (`armedFor`, `resetArmed`, `armedNow`): the confirm state is bound to the item it was armed on and ends on any change of selection, lane, filter, search, sort or layer, and the Confirm branch renders only for a Critical item.
3. **Overlay manager** (`syncInert`, `topOverlay`): one function recomputes what is inert from the overlay stack (sheets, V2 modal, V3 pane at 960 px and below); everything outside the top overlay is inert except the toast. The toast is now a child of the frame, z-index 12, above every sheet, modal and pane (top of a phone frame, bottom of a desktop frame while an overlay is open).
4. **Undo stack** (`ustack`, `pushU`, `liveU`): each skip keeps its own 6 s window; a later Approve or Deny no longer discards it (the toast offers "Undo skip"); `z` also works inside the modal and pane; when the last window ends the toast says "Undo expired".

| Finding | Fix |
|---|---|
| M1 | Focus manager: a disabled Prev or Next hands focus to the other nav button, never to Skip or Deny; guard window opens on any fallback. |
| M2 | Armed state bound to the armed item and reset by selection, lane, filter, search, sort and layer changes; Confirm renders only when armed on a Critical row. |
| M3 | `settle` after every handler: Show all, Clear filters, Retry, Show working, band Retry and "3 new" end on a row or the panel's control, never `body`. |
| M4 | Focus captured before `renderDetail` replaces the action row, restored after; `unlayer` falls back to the current row when the opener is hidden. Terminal retry keeps focus too. |
| M5 | Toast moved out of the dock/dmain into the frame (z 12), outside the inert subtree; `z` allowed with the modal or pane open. Hit-tested at 1280, 900, 640 and 520 px. |
| M6 | Overlay manager makes the strip, chips, drawer, list, hint bar and panels inert behind the 960 px pane; pane also reopens when the window is widened. |
| m1 | Undo stack plus "Undo skip" toast and "Undo expired" message. |
| m2 | "Clear all filters" row in the filter sheet and popover (disabled at 0 filters, keeps the lane). |
| m3 | Dock hint wraps instead of clipping; target line wraps to two lines; dock wraps at 900 px instead of 760. |
| m4 | `ended` added to the state-name, dot-name and dot maps; square dot. |
| m5 | Scrim tap ignored while the answer textarea has text; hint says to use Cancel. |
| m6 | Wrapped dock puts Prev and Next on the target row, actions on the second row (103 px, was 129); 480 px and below trims button padding and hides the position count. |
| m7 | "No severity" ranks between High and Medium; sort option says so. |
| m8 | Clipped asks get a middle ellipsis that keeps the tail (file name, command target); full text stays in the accessible description. |
| m9 | `.acts` has `role="group"`. |
| m10 | One rule: a, d and s act on the visible action buttons (the modal's while it is open, the pane's when open); with the V3 pane closed they do nothing and announce "Open the detail pane with Enter". |
| m11 | More menu closes when focus leaves it. |
| m12 | `live()` announces the failure once; the tray repeats it only where the row is not visible (mobile detail, modal). |
| n1 | "1 minute", "under a minute", "1 filter active". |
| n2 | Loading and error frames hide the count and age; empty and never hide the age (no stray dashes). |
| n3 | "? Shortcuts" always right-aligned. |
| n4 | Lanes renamed Plan/owner and Stuck/error, sub-labels in the lane sheet. |
| n5 | Panel buttons wrap and stay inside the frame at 160 px. |
| n6 | Desktop strip at 520 px and below uses "31m old", so the age is not truncated. |
| n7 | Switch state text is `aria-hidden`, so the name no longer repeats it. |
| n8 | Page note no longer claims a pane width animation (rule removed too); terminal dots enlarged to 11 px. |
| n9 | Selected-row scroll snaps to whole rows (no clipped half row under the chip bar). |

### Verification

Regression harness (kept in the scratchpad, not the repo): 160+ scripted focus and state checks over all four files, run after every change (M1 end-of-list focus at both ends, M2 re-arm via lane, filter, sort and search, M3 six exits, M4 modal and pane, M5 toast hit-test and `z` at four widths, M6 nothing tabbable outside the overlay at four widths, m1 undo stack and expiry, m2, m4, m5, m7, m9 to m12, n1, n2, n7, dock layout at 13 widths, ask clipping at five phone widths) plus a layout sweep (overflow and targets under 44 px, 8 states x 7-8 widths x 4 files). axe-core: 232 frames (4 files x 29 params x 2 themes) with zero violations; `incomplete` items are glyph-only buttons. Zero JS errors.

### Changed decisions

- Pane closed below 960 px now reopens on widening (it stayed closed, leaving V3 with no visible Approve).
- Lane names changed (n4) and unrated items rank after High (m7); both follow the finding's own evidence.
- Desktop toast sits at the bottom of the frame while an overlay is open (top placement covered the modal title).

### Declined

- None. Esc discarding a typed answer reply stays as is (round 6 judged it acceptable).
- Not verifiable here: screen reader output, forced-colors, safe-area insets, iOS keyboard.

## Round 7 fixes

Source: `review-round7.md` (0 BLOCKER, 0 MAJOR, 3 MINOR, 2 NIT). Mockups are regenerated from the same generator, so the page script stays byte-identical across the four files.

| ID | Fix |
|---|---|
| m1 | Undo reveals a restored row that the lane or filter hides: it switches to All, and clears filters only if they still hide it, and the live message says which ("Switched to All, the Question lane hid it."). `cur` lands on the restored row. |
| m2 | V3 desktop: the 960 px `matchMedia` handler moves focus to the current row's title when focus was inside the pane (or on body) as it closes. |
| m3 | V2 mobile tray at 260 px and narrower: Prev and Next share the first row, the actions sit in the rows below, action padding 4 px so Deny, Approve and Skip fit on one row at 195 px. Next is no longer orphaned. |
| n1 | Landscape target line: title truncates with an ellipsis, the "6 of 20 in All" count never clips. |
| n2 | Accepted, not changed: 160 px is below any device viewport (about 250% zoom of a phone), and the strip and tray already stay inside the frame. |

### Verification (round 7, scripted, scratchpad harnesses)

- Fuzz: 4 files x 150 sequences x 30 steps = 18,000 steps, same seeds as round 7, plus a new `undo-hidden` invariant (a restored row is never hidden after Undo). Zero m1 or m2 violations (`undo-cur`, `undo-hidden`, `focus-body` all 0). Remaining flags are the two known harness artifacts, re-confirmed: `toast-undo-dead` (V2 mobile seeds 1035, 1131: 100 ms later the toast reads "Undo expired") and `act-wrong-row` (`?state=handled` auto-removes row 0).
- Regression: skip, switch to Question lane, Undo in all four files restores the row, lane becomes All, live message says so; V3 desktop focus stays on the row title across 1280 to 900. Regression harness (`h6`) 164 of 164 pass, including the layout sweep.
- axe 4.11: 80 configs (states, layers, 160/195/260/320 px, light and dark): zero violations.
- Screenshots (scratchpad): `r7/sh7-narrow.png` (195, 260, 390, 160 px), `r7/sh7-landscape.png` (844x390).
- Not verifiable here: screen reader output, forced-colors, safe-area insets, iOS keyboard.
- `decision.md` still reads "Owner pick: PENDING".

## Round 8 fixes

Round 8 (fresh seeds 5000-5399, 64,000 fuzz steps, axe on ~330 loads per file) found 0 BLOCKER, 0 MAJOR, 0 MINOR, 2 NIT; see `review-round8.md`.

| Finding | Fix |
|---|---|
| n1: list `aria-label` counted the whole queue when a lane was selected | With a lane selected the label is now "Review queue, <Lane> lane, N items"; the All label is unchanged. Verified in all four files with `?lane=question` (3 rows, label says 3). |
| n2: page header said "round 6" | Round number removed from titles and subtitles. |

Regression check after the change: fuzz seeds 6000-6059 x 30 steps on all four files, zero findings, zero JS errors.
