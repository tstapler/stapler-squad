# R1 mockups round 4: unanchored UX/a11y review (V2 and V3, mobile and desktop)

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` at the working-tree state after commit 197c50679 (V1 out of scope). Findings were formed from rendered output and scripted interaction first; `review.md` / `review-round3.md` were read afterwards only to verify earlier fixes and avoid re-reporting.

## Method (all VERIFIED by running unless marked)

- Rendered through iframes of exact size (160, 195, 320, 360, 390, 500 px wide phone frames; 195x422 = 200% zoom; 844x390 landscape; 640/760/900/1024/1280/1440 desktop) in a headless browser, light and dark, and every `?state=`, `?ui=`, `?term=`, `?sel=`, `?lane=`, `?next=`, `?snack=`, `?modal=`, `?pane=` variant found in the HTML/JS. Screenshots are listed at the end.
- axe-core run on 120 mobile frames and 120 desktop frames (every state, both themes).
- Scripted keyboard paths (dispatched `keydown`, read `document.activeElement`), click paths, undo, skip-all, menu/sheet/modal/pane focus return, stepping Prev/Next to both ends, accept "3 new", Critical confirm timing. No uncaught JS exception occurred in any exercised interaction (each was run inside try/catch and none threw).
- Not verifiable here: forced-colors and `prefers-reduced-motion` emulation, real safe-area insets, the iOS keyboard (`visualViewport`), real device touch. Those are code-read only and marked as such.
- Mock limitation to know: above 420 px viewport the phone frame is pinned to 390 px, so 430 px was not testable as a distinct width.

## Counts

BLOCKER 0, MAJOR 11, MINOR 16, NIT 8.

No BLOCKER: nothing found that stops a reviewer from using either design, and the earlier round-3 blockers/majors (offline writes enabled, modal Esc, no desktop toast, missing states, no landscape, dead sheets) are verified fixed (see the last section). The MAJORs are mostly internal contradictions and one real AA failure that would mislead the owner or break a criterion.

---

## MAJOR

**M1. Active "Working" chip is unreadable (contrast 1.16:1). WCAG 1.4.3 fail, UX-31 / UX-35.**
`v2-desktop.html?lane=working`, `v3-desktop.html?lane=working`, light and dark, 1280x800 (axe `color-contrast` serious, 4 of 240 frames; mobile frames are clean). Evidence: `.chip.work{color:var(--mut)}` is declared after, and wins over, `.chip[aria-pressed=true]{color:var(--onpri)}`, so muted grey text sits on the primary-blue fill (light: `#4a5360` on `#1d4ed8`, axe 1.16; dark: `#aab3c0`, 1.17). Screenshot `work.png`: the chip is a blue pill with no legible label.
Fix: `.chip.work[aria-pressed=true]{color:var(--onpri);border-style:solid}`.

**M2. Critical "Confirm" is defeated by a double tap.** V2 and V3, mobile and desktop, any Critical row (`?sel=3`).
Evidence: `Approve` turns into `Confirm` in the same position and width; two `click`s 30 ms apart on `Clean build cache` (`rm -rf node_modules/.cache web-app/dist`) produced `Approved: Clean build cache. 13 remaining.`. There is no minimum interval, no position change and no second target. The armed state also reverts after a fixed 4 s (`armT`), which is short for a screen-reader or switch user (WCAG 2.2.1).
Fix: ignore the confirm click for about 400 ms after arming, move Confirm to a different position (or add a distinct Cancel beside it), and make the 4 s window extend on focus or be removed in favour of an explicit Cancel.

**M3. Undo on Approve/Deny promises something the system cannot do.** All four files.
Evidence: `act()` handles approve, deny and skip identically: the row is marked gone, the toast says `Approved: X. 13 remaining.  Undo`, and Undo restores the row (verified: need 13 -> 14, row back, focus on row). ux.md S9 / UX-13 only require Undo for Skip and Skip all. A real approval has already been written to the agent's terminal; "Undo" would only re-show a row. The page notes call it "a working Undo" without saying what is undone.
Fix: decide and state it. Either hold the decision for the Undo window (then the toast must say "Approving in 6 s", not "Approved"), or give Approve/Deny a toast without Undo (just "Approved, 13 remaining") and keep Undo for Skip, Dismiss and Skip all.

**M4. "Uncommitted" is classified four different ways.** All four files.
Evidence: the strip counts it as need-you (14 = 4+3+2+4+1, per the page note); the same note says "informational items (Idle, Complete, Uncommitted) say Dismiss"; the Skip-all sheet says "Idle, Complete and Uncommitted items only" but the button count is **6** (= Idle 3 + Complete 3; the Uncommitted row is not removed, verified: `need` stays 14 after Skip all); the filter sheet says "Hide informational: Idle and Complete"; the lane sheet / chip "Other 7" includes it. Row detail for `?sel=18` says "Commit or dismiss" with a Dismiss button.
Fix: pick one class. If Uncommitted needs the operator (it has a Commit action), call it need-you, drop "Dismiss" for it (use Skip), and remove it from the Skip-all copy and from "Informational". If it is informational, count 15 informational (7) and 13 need-you.

**M5. Filter and sort controls contradict the list they control.** `?ui=filter` and the default list, all four files.
Evidence: Filter button shows `2`; the sheet shows "Hide informational: On" and "This workspace only: On"; the list beneath still shows all six Idle/Complete rows and `All 20`. "Sort: Oldest first" is selected, but the list order is 14, 11, 9, 8, 7, 22, 19, 31, 18, 5 ... minutes (grouped by kind, with the 31 m "oldest" item 8th). So the strip's "oldest 31m" cannot be found at the top of an "Oldest first" list.
Fix: make the sample list obey the shown filter/sort (or set the toggles Off and the count to 0 in the default frame) and order the sample by the displayed sort.

**M6. Empty and filtered frames keep stale counts and live actions.**
(a) `v2-desktop.html?state=empty` (`d-e.png`): strip says "0 need you / oldest -" but every chip still reads All 20, Approval 4, Question 3, Plan 2, Stuck 4, Other 7, Working 4. (b) `v3-desktop.html?state=filtered`: body says "3 items hidden by filters" while the detail pane stays open showing an actionable Approve for an item that is not in the list. (c) Mobile `?state=filtered`: strip, picker and BottomNav still say "14 need you / All 20 / Review 14" under "3 items hidden by filters" (`v2m-d.png`), and the "All clear" empty frame still shows `Filter 2` active, so "All clear" may be a filter artefact.
Fix: drive chips and counts from the same state as the panel; close or blank the pane when the list is empty; in empty, show "Filters hide N" or clear the filter badge.

**M7. V3 disables Approve/Deny with no reason; V2 states one.** Differentiator for the V2/V3 choice. UX-15 / UX-16.
Evidence: `v2-mobile.html?state=offline` tray target line reads "Needs connection · <title>" (and "Needs fresh data" at 6 min). `v3-mobile.html?solo=fd&state=offline` and `v3-desktop.html?state=stalelong`: Deny and Approve render disabled (dashed) and the detail text contains no reason; the only explanation is a band above the list/chips ("Offline", "Showing data from 6m ago"), which does not say that these buttons are the thing that is blocked, and is not associated with the buttons.
Fix: V3 needs a reason line inside the pane/tray, or `aria-describedby` plus a visible hint under the disabled buttons.

**M8. The preloaded-terminal promise is not demonstrated, and its labels are ambiguous.** All four files; this is the owner's headline requirement.
Evidence: every neighbour gets a filled dot and the accessible name "Next item, terminal ready", yet each item (including the one just stepped to) lands on "Snapshot, going live"; stepping through all 20 items never produces "Live" (the terminal state is a global `term`, `render()` never changes it on step). So a filled "ready" dot leads to a snapshot, not a ready terminal. "Next ready" in the pill covers only the next neighbour while dots show on both; "ready" (dot) vs "Live"/"Snapshot" (pill) are two vocabularies. At `?term=connecting` or `failed` the dot still says "ready".
Fix: define dot states as the pill states (Live / Snapshot / Loading) and have a stepped-to neighbour arrive "Live" in the demo; use one word (for example "preloaded") for the neighbour state; if the next neighbour is failed/evicted, show that on the dot.

**M9. "Session ended" still offers Approve and Deny.** `?term=ended` (V2/V3 mobile detail, desktop modal/pane).
Evidence: pill says "Session ended, read-only", terminal prints `[session ended]`, and Deny/Approve remain enabled. ux.md S6: "Session ended with Skip/Close". Acting on a dead session's approval is the stale-data hazard of P8.
Fix: disable approve/deny and add the reason line when the terminal is ended; keep Skip and Open session.

**M10. The question-answer flow is not mocked, so UX-4 and UX-36 are untestable for either variant.** All four files.
Evidence: `Answer` only raises the toast "Answer sheet opens here: <title>"; options are text inside the `pre` ("1. Expand then contract ..."), not controls; there is no Send, no keyboard-open frame, no `visualViewport` handling (`grep visualViewport` = 0). Three of the 14 need-you items (and the three "new" ones) are questions, so this is a quarter of the workload and the main one-handed typing case.
Fix: add one answer frame per variant (options as >= 44 px buttons, Send above the keyboard) before the owner chooses.

**M11. At 200% zoom the tray and BottomNav take about 73% of a phone.** V2 list and V2/V3 detail at 195x422 (`zoom.png`).
Evidence: tray (3 stacked rows, about 190 px) + BottomNav 64 + strip two lines (about 96) leaves under one row of list; in detail the ask `pre` is clipped under the terminal. Nothing overflows horizontally (round-3 M2 is fixed), and content is reachable by scrolling, so this is a usability fail rather than a strict WCAG 1.4.4 fail.
Fix: at <= 260 px container width collapse the tray to a single scrollable row or a primary + "More" pair, and hide BottomNav labels.

---

## MINOR

**m1. Skip-all menu item renders "Skip all informational (   6   )".** V2/V3 mobile `?ui=more` (`v2m-e.png`): the count is a separate flex child with `justify-content:space-between`, which spreads "(", "6", ")" across the row. Fix: render the count as one string or right-align the number only.

**m2. Filter sheet opens with focus on "Oldest first".** All four (`focus=BUTTON "Oldest first"`). The sheet's first `aria-pressed=true` wins, so focus skips the title and the three toggles. Fix: focus the first control (or the dialog title via `tabindex=-1`).

**m3. Static toast frames are inconsistent with the page.** `?snack=1` (V2 mobile and desktop): toast says "Approved: Rework queue strip. 14 remaining." while that row is still listed and the strip says 14 (should be 13). `v3-mobile.html?solo=fl&snack=1` shows no toast at all (`v3m-g.png`, first frame), so that state link is empty. Also `?state=handled` leaves the "Already handled" row selected with Approve enabled, so a second tap could re-submit (UX-18 wants the row removed).

**m4. "Recent" toast action is a dead end.** `?state=vanished`: the button only dismisses the toast; no recent list exists (UX-17 asks for "Undo or a recent-list exit"). Label it "Dismiss" or mock the list.

**m5. With auto-advance Off the selection jumps to the first row after acting.** V2/V3 mobile (verified: skipping row 5 sets current to "Rework queue strip", row 1, and scrolls there). `act()` falls back to `v[0]`. Fix: stay on the neighbouring row, or the row that took the removed row's place.

**m6. Stepping and accepting new items do not manage announcements or focus.** Evidence: 19 Next clicks changed the position 1/20 -> 20/20 and `#live` stayed empty (UX-34 expects one debounced announcement per settled selection); accepting "3 new" (`?state=new`) moves focus to `BODY` (the band button is removed) instead of the current row (UX-27, UX-24).

**m7. Loading state is silent to assistive tech.** `?state=loading`: the skeleton list is `aria-hidden`, the real list is hidden, and `aria-busy` is set on the hidden list; no status text. Fix: a visually hidden "Loading review queue" in the live region.

**m8. Age figure is unlabeled where "oldest" is hidden.** At <= 360 px the strip reads "14 31m" (both labels hidden by the container query); at 390 it reads "14 need you 31m". A bare "31m" next to a count is cryptic (UX-7). Fix: keep a one-glyph label (for example a clock icon) or "31m old".

**m9. Offline: Skip stays enabled although the notes call it "the same queue operation" as Dismiss with Undo.** P8 says offline must never silently queue writes. The page notes do not say Skip is local-only. Either disable Skip offline or state it is client-side.

**m10. Prev/Next sit 8 px from Deny and Skip.** Measured at 390: Prev 8-52, Deny 60; Skip ends 330, Next 338. Only Approve/Deny/Skip have the 16 px separation. A mis-tap on Next -> Skip (6 s Undo) or Prev -> Deny is plausible on a thumb-driven tray (H4). Fix: 16 px gap or a visual divider.

**m11. Landscape phone is cramped.** 844x390 (`land.png`): v2 list shows about 3 rows; in detail the terminal is about 115 px tall after strip, ask, and tray, so "preloaded terminal" is barely visible. Acceptable for a first pass but note for R3.

**m12. The "Working" lane is a placeholder.** `?lane=working`: only "4 sessions working. Read-only." and a Back button, no list (ux.md S2 says it opens a read-only list), so the H6 claim that nothing is lost cannot be checked for the working items.

**m13. Desktop filter is a centred modal, and carries 3 toggles + sort only.** ux.md S3 specifies a popover anchored to the strip with search, reason, severity, program, category, tag, PR yes/no, diverged-only, direction and grouping. The frame cannot confirm those fit.

**m14. Top and right safe areas are not handled (code-read).** `viewport-fit=cover` is set, but `env(safe-area-inset-*)` appears only for the BottomNav bottom (twice) and left (landscape). The strip has no top inset and the dock/strip have no right inset; in landscape on a notched phone the Next button and More menu can sit under the cutout.

**m15. Help overlay content.** `v2-desktop.html?ui=help` (`d-f.png`): omits Skip all, Open terminal and the fact that `a`/`d` only work on Approval rows, and ends with the draft line "Final key map is decided in R4." inside the UI. Mobile hides help, which is fine.

**m16. Desktop "Auto" label.** At <= 1040 px the toggle reads "Auto" with a check mark (`dw-1024.png`); "Auto-advance" is the term in the menu, notes and aria-label.

---

## NIT

- n1. Error panel spacing differs from the other panels (title and body 4 px apart, others about 10 px) because the `role=alert` wrapper has no gap; copy differs for the same destination ("Go to sessions" in never, "Open sessions list" in error).
- n2. Dark theme: the ask `pre` (`#101521`) and the terminal area have almost no separation from the card (`#171c25`); the boundary relies on spacing only (`d-h.png`).
- n3. Prev/Next readiness dot (10 px) overlaps the chevron glyph tip at 44 px (`v3m-g.png` sel=3).
- n4. Toasts auto-dismiss at 6 s with no pause on hover/focus (WCAG 2.2.1 advisory; the Undo window equals the display time).
- n5. In `solo` frames axe reports `page-has-heading-one` (the strip heading is an `h3`); in production the app supplies the `h1`. Not a mock defect, noted so nobody chases it.
- n6. `--line` (`#7a8494`) on `--sel` (`#d9e5ff`) is 2.99:1, 0.01 below 3:1; no current element places a boundary there, but any bordered control on a selected row would fail.
- n7. State-index links in the page chrome measure 19 px tall (and appear in the tab order of the desktop pages ahead of the terminal); documentation chrome, not product, but they pollute keyboard testing.
- n8. Row order in the sample queue is grouped by kind, which makes "Plan 2" (22 m) and "Stuck" (31 m) look newer than approvals; fix with M5.

---

## Classes with no findings (checked, nothing real)

- Colour contrast outside M1: axe reported zero on 236 of 240 frames, light and dark; my own ratios for every kind border, severity text, warn, crit, band, disabled, toast action and ring are all >= 5.3:1 for text and >= 3.5:1 for borders on card (n6 aside).
- Target size: no interactive control under 44x44 in any product state at 390 px (list, detail, sheets, menu, tray, chips) or at 1280 px (axe and `getBoundingClientRect` over 240 frames); the only small elements are page-chrome links (n7).
- Horizontal overflow: none at 390, 360, 320, 195 or 160 px, and none at 640-1440 desktop.
- Focus: roving tab stop holds (one stop in the list, verified tab order on all four); menu Esc returns to More, filter sheet and skip-all return focus to their openers, V2 modal Esc returns to the row, V3 pane x/Esc returns to the row, Prev/Next at the ends move focus to the sibling control rather than `BODY`, Skip-all Undo restores all 6 rows. Skip-all sheet defaults focus to Cancel.
- Reduced motion: `@media (prefers-reduced-motion:reduce)` zeroes animation and transition (code-read).
- Count arithmetic in the default frame: 4+3+2+4+1 = 14 need-you, 14+6 = 20, lane chips 4+3+2+4+7 = 20, accepting "3 new" gives 17 / 23 and announces "3 new items shown, 17 need you" (verified). The contradictions are in M4-M6, not in the base numbers.

## Layout facts for the V2 vs V3 decision (measured, 390x844)

| Item | V2 mobile | V3 mobile |
|---|---|---|
| Top chrome | strip 52 px (6.2%) | strip 52 px (6.2%) |
| Bottom chrome (list screen) | tray 79 + BottomNav 64 = 143 px | BottomNav 64 px only |
| Total list chrome | 195 px = 23.1% (meets UX-1 <= 211) | 116 px = 13.7% (computed) |
| Full rows visible | 7 | 8 (computed: 728 / 90 px) |
| Approve from list | 1 tap after selecting (tray) | open detail, then Approve (2 taps, meets UX-3) |
| Reason for disabled actions | tray target line (M7) | none (M7) |
| Toast frame on list | present | missing (m3) |

Desktop: V2 keeps list full width with a 64 px dock plus a modal for detail; V3 shows list and pane together at >= 960 px (pane `clamp(420px, 52%, 640px)`, list keeps about 590 px at 1280), starts closed under 960 px. Both pass at 640/760/900/1024/1280/1440; V3 at 760 shows no visible affordance for the closed pane other than tapping a row (works).

## Verification of earlier rounds (spot checks, all VERIFIED by running)

| Earlier claim | Result |
|---|---|
| R3 B1 offline/stale-long disable writes | FIXED in V2 and V3 (Approve/Deny disabled and `aria-disabled`; Skip/Prev/Next stay). Reason text missing in V3: see M7. |
| R3 M1 V2 modal Esc/focus | FIXED (focus enters on Close, Esc returns to the row, hash cleared). |
| R3 M2 200% strip overflow | Overflow FIXED (strip wraps); tray share remains: M11. |
| R3 M3 oldest age at <= 360 | Shown ("14 31m") but unlabeled: m8. |
| R3 M4 "Acting on" chip over row | FIXED (22 px target line is part of the dock, does not cover rows). |
| R3 M6 desktop toast/Undo | FIXED; Undo restores (verified); semantics: M3. |
| R3 M8 missing state frames | FIXED (all S8/S9/S10 states exist); content issues remain in M6, M9. |
| R3 M9 landscape | FIXED (844x390 frame exists); m11. |
| R3 M10 lane sheet | FIXED (Done button, focus in, aria-modal, returns focus). |
| R3 M11 "Severity not recorded" | FIXED as "? No severity" on rows; full text in name and detail (matches UX-9). |
| R3 M12 "Open in backlog" visible | FIXED ("Open in backlog" with arrow). |
| R3 m4 Critical confirm cancel/timeout | Cancel (Esc) and 4 s revert FIXED; double-tap bypass remains: M2. |
| R3 n1 raw Go duration "31m0s" | FIXED ("31 min"). |
| R3 m15 Dismiss vs Skip | Resolved by the note, but Uncommitted breaks the rule: M4. |

## Screenshots (absolute paths, all under `/tmp/claude-1000/s/549287872060/scratchpad/shots/`)

- `v2m-a.png` V2 mobile list/detail, light and dark; `v2m-b.png` offline/stale/stale 6m/new; `v2m-c.png` empty/never/error/loading; `v2m-d.png` filtered/vanished/handled/actfail; `v2m-e.png` filter sheet/menu/skip-all/lane sheet; `v2m-f.png` terminal connecting/failed/ended/live; `v2m-g.png` toast/Critical detail/sel 3 list/next loading
- `v3m-a.png`, `v3m-g.png` V3 mobile list/detail and toast/critical frames
- `w-v2-list-narrow.png` 160/195/320/360 wide; `zoom.png` 200% zoom and 320x568, 360x640; `land.png` landscape 844x390
- `det-a.png`, `det-b.png` detail per kind (question, plan, stuck, uncommitted, error, complete, owner, approval without severity)
- `d-a.png` (default) `d-b.png` (modal/pane) `d-c.png` (filter) `d-d.png` (offline) `d-e.png` (empty/filtered) `d-f.png` (help/skip-all) `d-g.png` (toast/vanished) `d-h.png` (dark) `dw-1024.png` `dw-760.png` `work.png` (active Working chip, M1)
