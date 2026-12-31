# R1 mockups round 3: unanchored UX/a11y review (V2 and V3, mobile and desktop)

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` against `design/ux.md` (UX-1..UX-39, H1-H9) and `requirements.md`. V1 out of scope. Nothing in the repo was edited except this file. Findings were formed from rendered output before `review.md` was read; section "Claims in review.md" at the end checks its round-2 claims.

## Method (all VERIFIED by running unless marked)

- Rendered copies (scratchpad, not the repo) in a real browser via iframes at 160, 195, 320, 360, 390, 430 px (phone) and 640, 900, 1024, 1280 px (desktop), plus 844x390 landscape; states `?sel=none|3|6|11`, `?lanes=1`, `?snack=1`, `?state=offline|stale|new`. 200% text zoom emulated as half-width viewports (195 = 390 at 200%, 160 = 320 at 200%) because every size in the mockups is in px (a root font-size change has no effect).
- axe-core (from `website/node_modules/axe-core`), tags wcag2a, wcag2aa, wcag21aa, best-practice, run on v2m, v3m, v2d, v3d. Result: zero WCAG A/AA violations. Only best-practice moderate items: `landmark-one-main` (all four, no `<main>`), `region` (content outside landmarks: `ul`, `.tray`, `.lanes`), `landmark-unique` (v3m has two "Primary" navs because two frames are drawn side by side; artifact of the two-frame layout). UX-35 ("zero AA violations") is met for the static state only.
- Computed contrast for every distinct text/background pair in v2m (alpha-composited): nothing under 4.6:1. All text passes.
- Measured: strip 52 px (mobile, 6.2% of 844) and 56 px + 48 px chips (desktop); bottom chrome 120 px with tray, 64 px without; top plus bottom chrome 172 px (20.4%). 7 full rows visible above the tray at 390x844 (UX-2 met). Row heights 81 / 83 / 98 px.
- Keyboard and behaviour tested by dispatching key events and clicks in the page (v2d Enter/Esc, offline buttons, critical Approve). NOT verified: real device, screen reader, real Tab traversal with a physical keyboard (order read from source), dark mode and forced-colors (no support exists in the files, see N-class items).
- Screenshots (absolute paths):
  - `/tmp/claude-1000/s/549287872060/scratchpad/s1.png` (v2m default, sel=none, lanes, offline)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w1.png` (v2m 320, 360, 430, landscape, stale, new)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w2.png` (v3m 390 and 320)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w3.png` (v2d and v3d 1280)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w4.png` (v2d and v3d 1024 and 900)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w6.png` (200% text emulation)
  - `/tmp/claude-1000/s/549287872060/scratchpad/w7.png` (snackbar, armed Confirm, v3m offline)

Counts: BLOCKER 1, MAJOR 13, MINOR 17, NIT 11.

---

## BLOCKER

**B1. Offline (and stale) leave Approve and Deny fully enabled.** All four files, `?state=offline`, any viewport. Evidence: in v2d `?state=offline&sel=3` the dock buttons report `disabled:false, aria-disabled:null` for Deny, Approve, Skip, Prev, Next; the strip only swaps the text to "Offline" (screenshot s1.png right column, w7.png third frame). Breaks UX-15 ("approve/deny disabled with the reason Needs connection, Retry offered") and P8 (acting on stale data is the dangerous case); here the operator can approve a force push while offline and nothing says it will not be sent. Fix: in offline state set `disabled` plus `aria-disabled` on Approve, Deny, Answer, Nudge, Commit, keep Skip/Prev/Next; show the inline reason "Needs connection" in the tray/dock; put a Retry control in the status slot. For stale draw the threshold decision (UX S8): enabled with a "Data 2m old" qualifier, or disabled past N minutes.

## MAJOR

**M1. V2 desktop modal: Esc does not close it, focus is lost, nothing is trapped.** `v2-desktop.html`, Enter on a row. Evidence: after Enter the modal is `display:flex`, `document.activeElement` is `BODY`; dispatching Escape leaves it `flex` with hash still `#detail`. The page note claims "close with x or Esc". The close control is `<a href="#">`, the backdrop does nothing, and the modal's Deny/Approve/Skip/Open terminal buttons carry no `data-act` so they are inert and not tied to the selected row (there is already a docked toolbar doing the same thing, so two Approve buttons exist). Breaks UX-23, UX-25, UX-29. Fix: Esc handler removes the hash and returns focus to the originating row's link; move focus into the modal on open; make the close a `<button>`; wire or remove the duplicate actions (V3's rule: actions in one place).

**M2. 200% text/zoom: the strip overflows and the "More" button is unreachable.** v2m and v3m at 195 px (390 at 200%) and 160 px (320 at 200%). Evidence: `.strip` scrollWidth 277 vs clientWidth 195 and 160; child right edges: All-20 picker 175, Filter 227, More 277; documentElement scrollWidth 197 and 179 (horizontal page scroll). At 160 px the tray overflows too (172 vs 160) and Approve is a 44-58 px button holding the word "Approve" (clips). Screenshot w6.png. Breaks UX-32. Fix: at container width below about 260 px collapse Filter and More into the lane picker row or wrap the strip to two lines (let the strip height grow to 96 px); give tray buttons `min-width:max-content`, wrap to two rows or move Skip into overflow.

**M3. "Oldest" age is not visible on phones at 360 px and below, and disappears whenever a status state is active.** v2m, v3m at 320 and 360 px (w1.png: strip reads only "14 need you", then the All 20, Filter 2 and More buttons); at 390 the same slot is replaced by "Offline"/"Stale 2m"/"3 new" so the oldest age vanishes in those states. Breaks UX-7 ("count and oldest age are visible in the strip without opening anything"). The page note says "Count never lost" and omits this. Fix: keep a compact "31m" in the count cluster at all widths (e.g. "14 need you . 31m") and let the status slot take a second line or an icon replacing the "need you" word, not the age.

**M4. The "Acting on: ..." chip covers the ask text of the last visible row, and duplicates the title in V3 detail.** v2m at 320, 360, 390, 430 and v3m detail (w1.png, w2.png, w7.png): the pill sits over the last row's second line ("No activity for 31m0s - session may be stuck" is cut through by the pill at 390). The round-2 note admits "overlaps slightly"; it hides content on every scroll position because the list reaches under the tray (`padding-bottom:36px`, chip is about 20 px plus 4 px). In v3m detail the pill overlaps the terminal, though the header already names the item. Fix: drop the chip in V3 detail; in V2 list either add `padding-bottom` of at least the chip height plus 8 px so the last row stops above it, or show the target only through the toolbar's `aria-label` plus the highlighted row (the row is already marked by bar, ring and underline).

**M5. The status slot is mislabelled and its states are not controls.** All four. Evidence: `#slot` has `role="status" aria-label="Oldest item 31 minutes"` and the script only changes `innerHTML` to "Offline", "Stale 2m" or "3 new ▴"; the accessible name stays "Oldest item 31 minutes" while the visible text says Offline. It is a `span` with `tabindex -1`, so "3 new" cannot be tapped to accept (UX-27, S1 step 3) and "Stale 2m" has no Retry (UX-16). The glyph "▴" is unexplained. Fix: make the slot a `<button>` for new/stale (accept / retry), update `aria-label` together with the text ("Offline. Retry"), wording per ux.md: "3 new, tap to show", "Showing data from 2m ago", "Offline".

**M6. Desktop has no action feedback or Undo at all.** v2d, v3d. Evidence: `#snack` does not exist in either desktop file (`v2dSnackExists:false`); clicking Approve or Skip changes nothing visible and `ArrowDown`-style auto-advance happens silently. UX-13 (Undo at least 5 s), UX-17 (toast on vanished), UX-24 (live announcement "Approved, 6 remaining") are undrawn on the platform where the keyboard flow `a`/`d` exists. On mobile the Undo button only hides the snackbar (does not restore) and the snackbar text says "Approved: <title>" with no remaining count. Fix: add the toast (bottom-left on desktop, same Undo), an `aria-live="polite"` region announcing "Approved, N remaining", and make Undo restore the previous selection in the mock.

**M7. The headline requirement (preloaded neighbour terminals, instant prev/next) is communicated in only one static pill, and V2 mobile has no detail frame at all.** Evidence: v2m has no detail or terminal view (tap on a row only moves the highlight; `href="#detail"` is `preventDefault`ed); v2d shows it only inside a modal; v3 shows one frame with the pill "Last snapshot, syncing... (read-only)" (mobile) vs "Last snapshot, syncing... (read-only until live)" (desktop). Nothing shows warm/ready, connecting, failed ("Terminal unavailable", UX-20), session ended, or that the next/previous item's terminal is already loaded (no "next ready" dot on the chevrons, no instant-step indication). The pill is a plain `span` (no `role="status"`), the terminal block has no label, and the copy "syncing..." never says what it is waiting for or what the operator can do. Also content mismatch: v3d terminal shows `git status ... nothing to commit` for an item whose ask is `git push --force-with-lease`, while v3m shows the push transcript. Fix: draw four terminal states for one item (Ready, Snapshot syncing, Connecting, Unavailable with Retry); one copy string ("Snapshot, going live" / "Live") used on both platforms; a small ready indicator on prev/next; make the pill `role="status"`; make terminal text consistent with the ask.

**M8. No frames for almost every S8/S9/S10 state.** All four files. Absent: loading skeleton, empty "All clear", empty-never, hidden-by-filter, first-load failure, item vanished ("Resolved elsewhere"), "Already handled", inline action failure with Retry, terminal failed, session ended, Skip all confirm sheet, filter/sort sheet (the Filter button opens nothing), overflow menu (More opens nothing), shortcut help. Covered: offline/stale/new text only (and see B1, M5). UX-17..UX-22 each have no drawn state. The plan schedules these for R3, so this is a coverage gap, not a defect in what exists. Fix: add a state gallery before R3 sign-off, or add `?state=empty|loading|error|vanished|failed` to the existing pages.

**M9. No landscape phone layout.** v2m, v3m at 844x390 (w1.png, fourth frame). The phone frame is a fixed 844 px tall column 390 px wide centred in the page; at 390 px of viewport height the tray and BottomNav are below the fold and the page scrolls. S7 requires "landscape phone collapses the tray to a single row". Fix: size the frame with `height:100dvh` (and a landscape rule that merges BottomNav into the tray, hides `.cnt` text, and shows 2 rows).

**M10. The lane sheet has no close/Done control, no focus handling and does not work.** v2m `?lanes=1` (s1.png third frame). Evidence: `role="dialog"` without `aria-modal`; focus is not moved in, not trapped, and not returned; close is only the scrim tap or Esc (not discoverable on touch); selecting a lane closes the sheet but does not filter the list, does not move `aria-pressed`, and the picker label stays "All 20"; the "Working (read-only)" option looks identical to the others and sits under them with no separator. UX-23, S2 ("announces Showing 3 approvals"), UX-29. Fix: add a visible "Done" or close button, move focus to the pressed option and restore it to `#pick`, update the picker text and `aria-pressed`, add a divider and de-emphasis for Working.

**M11. Severity is omitted instead of "Severity not recorded".** v2m, v3m, v2d, v3d: Question, Plan review, Owner action rows and the "Run go test" Approval row (row 15) show no severity. UX-9 and P5 say an empty `risk_level` shows "Severity not recorded", never nothing. The round-2 note records the omission as a fix ("omitted when absent, accessible name omits it too"), which is the opposite of the spec; it also makes the second line vary between rows. Fix: render a muted "? Not recorded" token (text plus glyph) and include it in the aria-label; or record a decision overriding UX-9 in `decision.md`.

**M12. Plan and Owner "Open in backlog" is only in the aria-label.** v2m `?sel=6`, `?sel=7` (w1.png, fifth frame): the visible button reads "Open", identical to the Error and Idle button that opens a session (different destination). UX-6 requires the button to be labelled "Open in backlog" and say it leaves the page. Fix: visible text "Open in backlog" (it fits at 390: button is flex 1.4) and an external-link glyph; use "Open session" for error and idle.

**M13. Desktop nav drawer is unlabelled and not operable.** v2d, v3d: `<nav aria-label="Primary">` contains four `<span>`s with single letters S, R, B, ? (not links, not focusable, no accessible names; "?" is presumably help). Keyboard users cannot reach navigation; shortcut help (S10) is not discoverable anywhere (V3 has no hint footer at all, V2 only shows the hint at 1040 px and above). Fix: real `<a>`/`<button>` elements with `aria-label` and `title`, visible text labels at 64 px width are tight so use icons plus tooltips; add a "?" button with `aria-keyshortcuts`; give V3 desktop a one-line key hint in the strip or pane footer.

---

## MINOR

**m1. Focus ring and selection are visually the same colour and weight.** v2/v3 list: selected row has inset 6 px bar plus 2 px ring `#1d4ed8`; keyboard focus adds a 3 px `#0b3bbd` outline at offset -3 (`.row:has(.title:focus-visible)`). A user cannot tell whether the keyboard focus is in the list or has moved to the tray. Fix: focused state adds a 2 px white inner gap or a different offset, or a dashed outer outline.

**m2. Row heights are not fixed.** v2m: 81, 83 and 98 px (rows with the "needs AskSnippet" tag wrap to a third line). H2 says fixed height with clamp. The placeholder tag is the cause and disappears in production, but the mock currently shows the rows jumping 17 px. Fix: put the tag on the kind line or truncate the ask line at one line so rows stay 81.

**m3. Prev/next in V3 mobile detail are in the top header, the primary actions are in the bottom tray.** w2.png. Stepping means a thumb trip to the top-right corner on every item (H4, UX-5 stepping speed), while V2 puts chevrons beside Approve. Fix: also put chevrons in the V3 tray (it has room: 3 buttons) or add swipe as accelerator (P6/H5); keep the header ones for the back/next count.

**m4. Critical Confirm state has no cancel/timeout and reuses Deny's red.** v2m `?sel=3` after one tap (w7.png): the Approve button turns dark red "Confirm" next to the red-outlined Deny. A tired operator can read red as deny. No auto-revert, no Esc, accessible name changes but no live announcement. Fix: revert after 4 s or on selection change/Esc; style Confirm as primary with a "Critical:" prefix ("Confirm approve") and announce it via the status region.

**m5. Desktop pane at 900 px is a non-modal overlay that hides the list's right edge and part of the selected row.** v3d at 900 (w4.png bottom). It has no scrim, no `aria-modal`, no focus move, keeps the list interactive behind it, and hides ages. Fix: treat under 960 px as a modal (scrim plus Esc plus focus trap), or reduce to a bottom sheet.

**m6. Lane chip row gives no scroll cue.** v2d/v3d at 640-1024 (w6.png, w4.png): "Other 7" is cut and "Working" is off-screen with no fade (ux.md S2 asks for a fade or partial cue; a partial chip is visible, which is arguably the cue, but `scrollbar-width:none` removes the scrollbar too, and the list has none either). Fix: add an edge mask or chevron button.

**m7. Auto-advance toggle is a button whose state is in its label.** v2d/v3d: `aria-label="Auto-advance on"` with text "Auto ✓". It has no `aria-pressed`, the label does not match the visible text for voice control ("Auto"), and "Auto" alone is cryptic. Fix: `aria-pressed` plus "Auto-advance" text (or icon plus tooltip).

**m8. Lane picker accessible name does not match its visible text.** v2m: visible "All 20 ▾", name "Lane: All, 20 items. Change lane". Voice control ("click All 20") fails (2.5.3 Label in Name by punctuation) and the menu role is `aria-haspopup="dialog"` without `aria-expanded`. Fix: name "All 20, change lane" and manage `aria-expanded`.

**m9. Row accessible name omits the ask and repo.** All four. The link name is "Approval, High, 14m in queue, <title>"; the ask line, repo and branch are in the list item but not the name, so a screen-reader user scanning by links hears no command (UX-30 names title only; the safety-critical text is the command). Fix: add `aria-describedby` pointing to the ask line.

**m10. Toolbar role without toolbar keyboard behaviour.** `role="toolbar"` on the tray/dock but no arrow-key roving; ARIA APG expects it. Either drop the role (use `group`) or implement it.

**m11. Terminal and ask panel regions have no roles/labels.** v3m, v3d, v2d modal: `.term` is a bare `div` (no `role="log"` or `aria-label`), the ask panel has no heading, so the detail has a single `h2` and no landmarks. Fix: `role="region"` with `aria-label="Terminal (read-only snapshot)"` and a heading for the ask.

**m12. No `<main>` and content outside landmarks (axe best-practice).** All four (landmark-one-main, region). Fix: wrap list and strip in `<main>`.

**m13. No dark mode, forced-colors or safe-area support.** `grep` finds none of `prefers-color-scheme`, `forced-colors`, `safe-area-inset`, `100dvh`, `visualViewport` in any file; the viewport meta lacks `viewport-fit=cover`; BottomNav bottom padding is a hard 8 px. UX-31 requires contrast in both themes; UX-36 requires safe-area. In forced-colors the selected row's inset `box-shadow` (bar and ring) is dropped by the UA, leaving only the underline. Fix: add `viewport-fit=cover`, `padding-bottom:max(8px,env(safe-area-inset-bottom))`, a `prefers-color-scheme:dark` token set, and a `forced-colors` rule using `outline` plus `Highlight`.

**m14. Overflow semantics: the "More" and "Filter" buttons are not wired to anything.** All four: no menu, no sheet. It is acknowledged as R3 work but the prototype gives a dead tap on the two most common strip controls. Fix: stub the sheet and menu or mark them as inert.

**m15. Dismiss vs Skip.** v2m `?sel=11`, `?sel=13`: informational rows use "Dismiss" while action rows use "Skip" and the Skip semantics (UX-13, Undo, Skip all) are the same. Different verbs for the same queue operation. Fix: pick one verb (suggest "Dismiss" for informational, and say so in the legend) or use Skip everywhere.

**m16. Tray targets at 320 px.** v2m 320: tray buttons Deny/Approve/Skip are at least 44 px (verified); gap 16 px; no violation. But Prev/Next are removed at 360 px and below, so step-by-step navigation exists only via row tap and auto-advance; there is no way to move to the next item without acting on it or scrolling (Skip does skip and mutates). Fix: show chevrons as 36 px icon-only at 320, or add swipe.

**m17. Contradictory count surfaces.** "14 need you" (strip), "Review 14" (BottomNav), "All 20" (picker), "1 of 20" (target chip), list label "20 items: 14 need you, 6 informational". All consistent numerically (verified: lane sums 4+3+2+4+7 = 20, plus Working 4 outside), but the "1 of 20" position includes informational rows while the headline says 14, and the BottomNav badge has no unit. Fix: label "Review, 14 need you" in the BottomNav `aria-label`; make the position read "1 of 20 in All".

## NIT

- n1. Raw Go duration "31m0s", "18m0s" in the stuck ask (`No activity for 31m0s - session may be stuck or waiting`): format as "31 min"; replace the hyphen with a dash or period.
- n2. Age wording varies: "31m old", "need you . oldest 31m", "14m in queue", "14m"; pick one.
- n3. Kind vs lane vocabulary: lane "Approve" vs kind "Approval"; "Complete" vs "Task completed"; "Other 7" hides what is in it.
- n4. Type scale uses 11, 12, 13, 14, 15, 16 and 22 px; 11 px for `needs` tags and BottomNav at 360 px is small. Collapse to 12/14/16.
- n5. The title in the mobile strip is hidden below 440 px; the page then has no visible heading (BottomNav "Review 14" carries it). Acceptable, but add the heading to the accessible tree (it is, as `h1` hidden) and note it.
- n6. `.sheet h2` "Lane" uses `--mut` at 14 px bold on white; passes (7.8:1) but reads as a caption; use 16 px.
- n7. Row titles for Plan and Owner repeat the kind label ("Owner action: license header" next to the "Owner action" tag).
- n8. Desktop rows leave about 800 px of empty space between the ask line and the age at 1280 in V2 (w3.png): consider a max row width or a second column (repo/branch).
- n9. `.ib` count badge "Filter 2" does not say what 2 is; aria-label does ("2 active"). Add a title.
- n10. The Prev/Next glyphs "‹" and "›" at 22 px are tiny relative to their 44 px buttons; use chevron SVGs with visible weight.
- n11. V3 mobile frame labels "1. List (tap a row)" and "2. Detail (full screen)" are `b` elements, not headings; presentation only.

---

## Verification of claims in `review.md` (round 2)

| Claim | Result |
|---|---|
| "Esc closes sheet/snackbar" and the page note "close with x or Esc" (V2 desktop modal) | Sheet and snackbar: TRUE. Modal: FALSE (M1). |
| "Roving tabindex, one Tab stop in the list" | TRUE (axe/DOM: only the current `.title` has tabindex 0; v2m `stripTabbables` counts every button, not rows). Focus after Enter on desktop goes to `BODY`. |
| "Snackbar with Undo (6 s) after Approve/Deny/Skip" | PARTLY: mobile only; Undo does not restore; no desktop snackbar (M6). |
| "Critical rows need a second Confirm tap" | TRUE for Approve (`a` also arms); Deny has no guard; see m4. |
| "Strip at 390 no longer truncates... Count never lost" | TRUE for count; the oldest age is lost at 360 and below and in all state slots (M3). |
| "Phone is a true 320 frame; tray holds 3 actions with 16 px gaps" | TRUE (measured, all tray buttons at least 44 px at 320, 360, 390). |
| "All buttons, chips and icon buttons at least 44 px" | TRUE at the sizes tested (axe/measure: only the 20 px title links are small and their `::after` covers the row). Fails at 200% (M2). |
| "Focus outline 3 px #0b3bbd present, .ib stays 44 px" | TRUE in CSS (selector closed); focus ring vs selection ambiguity noted (m1). |
| "Severity not recorded is omitted" | Implemented as claimed, but that contradicts UX-9 (M11). |
| "bottom chrome 120 px / 64 px" | TRUE (tray 56 + BottomNav 64). |
| "Reason-aware actions" | TRUE (Answer, Open, Nudge, Commit, Dismiss render per kind); visible label for Plan/Owner is only "Open" (M12). |
| "Chip overlaps the bottom row's text slightly" | UNDERSTATED: it cuts through the last row's second line at every width (M4). |
| "axe not run" | Now run: zero WCAG AA violations, best-practice items only. |
