# R1 mockups round 5: unanchored UX/a11y review (V2 and V3, mobile and desktop)

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` at the working-tree state after commit f520c17ee (V1 out of scope). Findings were formed from rendered output and scripted interaction first. `review.md`, `review-round3.md`, `review-round4.md` and `decision.md` were read afterwards, only to verify earlier fixes and to avoid re-raising the owner decisions.

## Method

- Rendered in a headless browser through same-origin iframes of exact size (160, 195, 260, 320, 360, 375, 390, 430 px phone; 195x422 = 200% zoom; 844x390 landscape; 420/512/640/760/900/1024/1280/1440 desktop), light and dark, for every `?state=`, `?ui=`, `?term=`, `?sel=`, `?lane=`, `?next=`, `?snack=`, `?modal=`, `?pane=`, `?autoadv=` variant found in the source (29 params per mobile file, 29 per desktop file).
- axe-core 4.14 on every one of those frames in both themes (120 mobile, 144 desktop-and-width frames) plus 72 interaction frames (each lane, armed Critical, after-skip toast, answer with keyboard), with an error hook injected into copies of the four files (zero uncaught JS errors in any frame).
- Scripted: focus return for menu, filter sheet, skip-all, lane sheet, help, V2 modal and V3 pane; tab-stop counts; focus-indicator presence on 77-83 controls per file per theme; count arithmetic through four filter toggles in all four files; double-click and key-repeat behaviour; V2 vs V3 text diff of both frames for every param.
- Not verifiable here (code-read only): forced-colors, reduced-motion emulation, real safe-area insets, iOS keyboard, text-only 200% zoom, a real screen reader. Findings that depend on those are marked INFERRED.

## Counts

BLOCKER 0, MAJOR 4, MINOR 6, NIT 7.

## BLOCKER

None. Nothing prevents either design from being used or judged.

## MAJOR

**M1. A second activation approves, denies or skips an item the operator never saw; a held `a` key also confirms a Critical approval.** V2 and V3, mobile and desktop. P8, UX-12, Decision 3.
Evidence (VERIFIED, scripted, no delay between events):
- Two `click`s on Approve in the detail tray: first approves "Rework queue strip", the second approves "Add review_queue flags" (title changed Rework -> Add flags -> Clean build cache, nav badge 14 -> 12). Same for Deny and Skip; a rapid Skip also loses the first Undo, because `hist` is overwritten.
- Three `keydown` `a` events (the second and third with `repeat:true`): approved item 6, approved item 7, then armed the Critical `rm -rf node_modules/.cache web-app/dist`. A repeat event 650 ms later then sent "Approval sent: Clean build cache. 11 remaining." (v2-desktop and v3-mobile). `act()` and the key handler never check `e.repeat`, and the Critical guard (`Date.now()-armedAt<500`) only blocks the first half second, so holding the key through that window confirms.
The advance is immediate and the next item's Approve sits in the same place, so a double tap or a held key approves items the operator has not read. Decision 3 chose a 0.5 s guard on the tap path; it does not cover the keyboard repeat path or the double tap on non-Critical items.
Fix: ignore `e.repeat` for `a`, `d`, `s`; after any advance disable the action buttons for about 400 ms (or bind the click to the item id that was on screen at pointer-down and drop it if the selection changed); make Critical confirm require a deliberate action that `a` cannot repeat (Enter or tap on the Confirm button only, `a` while armed cancels or does nothing); keep one Undo per skip or queue them.

**M2. An emptied lane says "All clear" and offers only "Show working", while other lanes still need the operator.** V2 and V3, mobile and desktop. UX-21, ux.md S2 ("No approvals. All clear" with a "Show all" exit).
Evidence (VERIFIED, scripted): `?lane=plan`, skip the two Plan items. Panel text: "All clear / 4 agents working. Checked 12 s ago. / Show working (4)". The strip simultaneously says 12 need you and the Plan chip reads 0. Emptying a lane is the normal end of lane-based triage, so this is the common path, not an edge. The only exit in the panel leads to the Working list; the way back to All is the chip or picker, not named in the panel.
Fix: when the active lane is empty but the queue is not, show "No plan items. 12 need you in other lanes." with a primary "Show all" (and keep "All clear / Show working" for a truly empty queue).

**M3. The ask line is clipped by about 3 px at 375, 360 and 320 px wide.** V2 and V3 mobile list (`?solo=fl`), the most common phone widths; H2, UX-8.
Evidence (VERIFIED by measurement and screenshot `z2.png` first frame): at 375, 360 and 320 the `.l3` ask wraps to two lines, its clamp box is 30 px tall while two lines need 33 px (`scrollHeight 33, clientHeight 30`), so the second line's descenders are cut: "waiting." on "Fix flaky e2e", "strip" on the selected "Rework queue strip", "Which migration strategy?". 4 rows at 375, 5 at 360, 7 at 320 are affected; at 390 and 430 none is (a single line fits). At 320 "Add review_queue flags" needs three lines and loses the third.
Fix: size the clamp to `2 * line-height` (`max-height: calc(2 * 1.4em)` or `line-clamp` with `line-height` in px and matching `height`), or raise the row to 94 px at <= 380 px; add `text-overflow` ellipsis through `-webkit-line-clamp` so the cut is a clean ellipsis.

**M4. axe `label-content-name-mismatch` (serious, WCAG 2.5.3, level A) on the status band button.** All four files, `?state=offline`, `?state=stale`, `?state=stalelong`, both themes (24 of 264 axe runs; every other frame in every state is clean). UX-35 requires zero AA violations.
Evidence: `.band-b` has `aria-label="Offline. Retry"` / `"Showing data from 2m ago. Retry"` while its visible text is two adjacent spans with no whitespace ("OfflineRetry"), so the label does not contain the visible text. `3 new, tap to show` (one span) passes.
Fix: remove the `aria-label` (the glyph span is already `aria-hidden`) or make it equal the visible text, and put a space between the text spans.

## MINOR

**m1. At <= 360 px the strip reads "14 31m old": a number with no noun.** V2 and V3 mobile list; UX-7 (count and oldest age answer "is anything blocking?"). Round 4 fixed the age label ("31m old") but the container query still hides both "Review" and "need you", so the count is bare at 360 (the most common Android width), 320, 195 and 160 (`z1.png`, `z2.png`). Fix: keep "need you" and drop "old", or pair the number with an icon plus `aria-label`.

**m2. The action-failure reason never appears next to the action in the detail frame.** `?state=actfail`, V3 mobile detail (and V2 mobile detail), `m2C.png` fourth frame. The Approve button becomes "Retry" but the only message ("Approve didn't send. Retry or skip.") is on the list row. V3 mobile has no tray on the list, so the operator who tapped Approve in the detail never sees the cause (UX-19 wants it with the row and the action; the detail text of V3 `?state=actfail&solo=fd` contains no error string, VERIFIED by text dump). Fix: show the message in the same reason line used for "Needs connection" above the tray.

**m3. Page note claims one vocabulary for dots and pills; the code has two.** All four files, notes paragraph "the dot on Previous and Next uses the same words as the terminal pill". Pill words are "Live", "Snapshot, going live", "Connecting...", "Terminal unavailable", "Session ended"; the neighbour label and chevron `aria-label` say "Live", "Snapshot", "Loading", "Unavailable" (`PILL` vs `STN`/`DOTN`). "Connecting" vs "Loading" is the one state with two names, and ux.md UX-20 says "Connecting...". Fix: use "Connecting" in `STN`/`DOTN`, or change the note.

**m4. V2 desktop dock stops naming its target between 760 and 640 px, and the dock overflows below that.** `v2-desktop.html` 760 ("Acting on: Rewo..."), 640 (the text collapses to a single stray pixel next to Prev), 420 (Skip is cut, Details and Next are outside the frame; the 3rd line of rows is clipped). `w2.png`, `w3.png`. The dock's naming of the target is the safety cue of V2 (note: "names its target"). axe and my overflow scan do not see it because the dock clips with `overflow:hidden`. Below 640 the desktop file is arguably out of range, but 640-760 is a real desktop window. Fix: let the label truncate with a `min-width` of about 14 characters and wrap the buttons under it below 760.

**m5. The global BottomNav badge follows a local filter.** `?state=filtered` (all four): strip "0 need you", picker "All 0", nav "Review 0 need you" while 14 items need the operator; toggling "This workspace only" drops the nav badge 14 -> 11, "High and Critical only" -> 3, with no marker on the badge. Evidence of harm: the badge exists to say "something needs you" from other pages; a stale narrow filter on this page makes it say 0. Note: the page note ("Every count ... obeys the same filter state") states this as intended, so this is a challenge with the harm above, not a missed bug. Fix: keep the nav badge on the unfiltered need-you count and show the filtered count only in the strip.

**m6. Toast text is likely announced twice (INFERRED).** `.snack` has `role="status"` (polite live region) and `snack()` also calls `live(msg)` into `#live` (`role=status aria-live=polite`) with the same string. Most screen readers read both. Fix: drop one (keep `#live`, set the toast to `role=presentation`, or stop calling `live()` from `snack()`).

## NIT

- **n1.** V3 desktop pane shows "Open terminal" next to an already visible terminal; V2 desktop dock shows "Details" for the equivalent step. Same affordance, two names, and in V3 the button's meaning is unclear (it only raises a toast). Pick one name and one placement before the owner compares V2 and V3.
- **n2.** The static "Preloaded terminal states" gallery at the bottom of each page contains live controls: the "Terminal unavailable" example has a real Retry (`data-act=termretry`) that sets the *selected* item's terminal to "connecting" when clicked, and five `.tbody[tabindex=0]` tab stops. Make the gallery inert (`inert` or no buttons).
- **n3.** Keyboard hint bar: V2 desktop reads "a/d" with no verbs, V3 reads "a/d approve/deny". Make them identical.
- **n4.** The default mobile list frame is pre-scrolled to the selected 6th row, so the two oldest rows (31 m and 28 m, the ones the strip's "oldest 31m" refers to) are above the fold in both versions (`a1.png`); `?sel=none` keeps that same scroll offset although nothing is selected. Reset scrollTop to 0 for `sel=none` and for the documentation frame.
- **n5.** `pre` blocks break mid-token (`feature_flag_spe` / `cs.go`) and a lone "●" bullet is left on its own line in the terminal for `Edit(server/services/flagsvc/feature_flag_specs.go)` at 390 (`m2C.png` second frame). Use `overflow-wrap:anywhere` only after path separators, or `word-break:break-word`.
- **n6.** `decision.md` table still says V2 puts lanes "behind an 'All 14' picker" and that V3's phone uses "the V2 tray"; the mocks now show "All 20" and V3 mobile has no tray on the list. The owner reads this table when choosing.
- **n7.** `.desk{min-height:520px}` is taller than a 200%-zoom viewport (640x450 in `q1.png`), so V2's dock is below the fold there; the real shell may differ, so treat as a layout-budget note.

## Classes checked with nothing real found

- Colour contrast: axe `color-contrast` has zero violations in all 264 static frames and 72 interaction frames, both themes, including active Working chip and armed Critical. Only "incomplete" items are non-BMP glyphs (`▲ ■ ● ✕`), which are decorative and have text beside them. (round-4 M1 verified fixed.)
- Target size: no interactive control is under 44x44 in any product frame at 390 or 1280 (and at 1440/1024/900/760/640/420/320 desktop widths); the only sub-44 elements are the 24 px radio inputs inside 48 px label rows (`?ui=answer`), and `.title` links, which are stretched to the whole row by `::after`.
- Horizontal overflow: none at 160, 195, 260, 320, 360, 390, 430 mobile or 320-1440 desktop in the page flow (m4 is clipping inside the dock).
- Focus: one roving tab stop in the list on all four files; menu, filter sheet, skip-all, lane sheet and help all move focus in and return it to the opener on Esc; V2 modal Esc and close button, V3 pane Esc and x return to the row; all 77-83 focusable controls per file show an outline or ring in both themes.
- JS errors: none (injected error hook, every frame and scripted interaction).
- Counts: strip, chips, picker, nav badge, list `aria-label`, Skip-all count and filter badge agree after each of four filter toggles in all four files (20 -> 14 -> 11 -> 3 -> 0 need-you, lane chips always sum to All). Base arithmetic 4+3+2+4+1 = 14 and 14+6 = 20 holds.
- V2 vs V3 shared behaviour: text of both frames for all 29 params differs only by the tray on the V3 list frame (and the answer sheet host frame, by design). No drift found.
- Terminal-state vocabulary: pill, `thead` copy, dot words and chevron labels are consistent apart from m3.

## Verification of earlier fixes (round 4 list)

| Round-4 item | Status now |
|---|---|
| M1 Working chip contrast | Fixed (axe clean on `?lane=working`). |
| M2 Critical double tap | Tap path fixed (0.5 s guard, Cancel/Confirm positions); key-repeat path open: M1 above. |
| M3 Undo on Approve/Deny | Fixed (toast "sent", Close). |
| M4 Uncommitted classes | Fixed (need-you, Skip verb, Skip all count 6, filter copy agree). |
| M5 Filter and sort vs list | Fixed (list obeys toggles; order is oldest first, 31, 28, 22, ...). |
| M6 Empty/filtered counts | Fixed for static frames; empty *lane* regressed in wording: M2. Nav badge tied to filter: m5. |
| M7 V3 offline reason | Fixed (V3 detail shows "Needs connection"/"Session ended" above the tray). |
| M8 Terminal progression | Fixed (current item snapshot -> live, neighbours Live/Loading dots); vocabulary wording: m3. |
| M9 Ended session actions | Fixed (Approve/Deny disabled, Skip stays). |
| M10 Answer flow | Fixed (radio sheet, 48 px rows, Send disabled until chosen, keyboard frame). |
| M11 200% tray | Improved (BottomNav hidden at <= 260, tray 100 px at 195). |
| m1-m16, n1-n8 | Spot-checked: m1 (menu count), m2 (filter focus lands on the title), m3, m4, m5, m6, m7, m10 (16 px gaps at 390), m12 (Working list), m15, m16, n1, n2 (bordered `pre`), n3, n6, n7 verified fixed. m8 partly (see m1 above). |

## Challenges to listed decisions (new evidence only)

- Decision 3 (Critical confirm, 0.5 s guard, no timeout): holding `a` past 0.5 s confirms; see M1. Not re-arguing the position or the guard length.
- No other listed decision is challenged. Decision 8 (Auto-advance cosmetic) stands; `?autoadv=off` renders the toggle as On, which is covered by the same note.

## Screenshots (absolute paths)

All under `/tmp/claude-1000/s/549287872060/scratchpad/r5/`:
- `a1.png` V2 and V3 mobile list and detail (n4); `m2A.png` loading/empty/error/never; `m2B.png` filtered/offline/stale/new; `m2C.png` stalelong/vanished/handled/actfail (m2, n5); `m2D.png` terminal connecting/failed/ended/next loading; `m2E.png` answer, keyboard, filter sheet, lane sheet; `m2F.png` menu, skip-all, toast, sel=none
- `p1.png` V3 mobile toast/offline/ended/answer; `p2.png` V3 critical, working lane, V2 answer and keyboard answer
- `z1.png` 195x422, 160x400, 320x568 frames; `z2.png` 360x780, 430x932, landscape (M3, m1)
- `d1.png` V2 desktop 1280; `d2.png` V3 desktop 1280; `w1.png` 900; `w2.png` 760; `w3.png` 640 and 420 (m4); `q1.png` 640x450 (n7); `k1.png` dark mobile
