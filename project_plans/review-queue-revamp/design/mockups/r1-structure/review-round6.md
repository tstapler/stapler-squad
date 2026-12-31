# R1 mockups round 6: unanchored UX/a11y review (V2 and V3, mobile and desktop)

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` at the working tree after commit c81073810 (V1 out of scope). Findings were formed from rendered output and scripted interaction first; `review.md`, `review-round3.md`, `review-round4.md` and `review-round5.md` were read afterwards, to verify earlier fixes and avoid re-raising the owner decisions. None of the findings below re-argues a listed decision.

## Method

- Rendered in a headless browser through same-origin iframes of exact size: phone 160, 195, 260, 320, 360, 375, 390, 430; 195x422 (200% zoom); 806x390 landscape; desktop 420, 520, 640, 760, 761, 900, 961, 1024, 1280, 1440. Light and dark. Every param found in the source (30 `?state/ui/term/sel/next/snack/lane/modal/pane` variants).
- axe-core (from `web-app/node_modules`) on 240 frames (4 files x 30 params x 2 themes, 390 phone / 1280 desktop), plus an `incomplete` re-run. Interaction measured with scripted `KeyboardEvent`s and `click()`s: rapid and held keys, Undo timing, Undo after a second action, Critical arm/cancel/confirm, lane and filter changes while armed, focus after every exit path, modal/pane/menu/sheet behaviour, 132 filter x lane combinations for count consistency, V2 vs V3 text diff for 32 params, target-size and overflow scans at 8 phone and 8 desktop widths x 8-9 states.
- Not verifiable here (code-read only, marked INFERRED): real screen reader output, forced-colors, safe-area insets, iOS keyboard, text-only zoom, JS errors at page load (my scripted runs threw none).

## Counts

BLOCKER 0, MAJOR 6, MINOR 12, NIT 9.

## BLOCKER

None. Zero findings in this class.

## MAJOR

**M1. A disabled Previous/Next button hands focus to Skip or Deny; the next Enter acts on an item the operator has not read.** V2 mobile tray (`?solo=fl`), V3 mobile detail tray (`?solo=fd`), V2 desktop dock. P8, UX-12, UX-24. REPRODUCED.
Evidence: at "2 of 20", focus Previous and click. Selection moves to "Refactor streamhub" (item 1), Previous becomes disabled, and `document.activeElement` is `Skip: Refactor streamhub` (V2 mobile, V3 mobile, V2 desktop). On an Approval row it would be Deny. Cause: `actsRender()` restores focus with `$(fk+':not(:disabled)') || $('button:not(:disabled)')`; with Prev disabled the first enabled button in the tray is the first write action. The 0.4 s settle guard only starts after a write, so it does not cover this. V3 desktop pane is safe (its nav-only group falls back to Next), so V2 and V3 also differ.
Fix: when the focused nav button becomes disabled, move focus to the other nav button (or the row), never to a write action; keep the settle guard window open for 0.4 s after any focus fallback.

**M2. A Critical approval stays armed when the selection changes through a lane or filter change, and Confirm then approves a different row.** All four files. Decision 3 says armed "stays armed until Cancel, Esc or a change of selection". REPRODUCED.
Evidence (V2 mobile `?sel=3`): press `a` on "Clean build cache" (`rm -rf ...`), tray shows Cancel and Confirm. Open the picker, choose Question. `cur` becomes "Pick migration strategy", the tray still reads Cancel/Confirm with "Critical: confirm to approve, or cancel", and a tap on Confirm after 0.5 s gives the toast "Approval sent: Pick migration strategy. 13 remaining." for a Question that has no Approve at all. `disarm()` is only called from `move`, row click, Undo, `act` and Esc; `setLane`, `filtersChanged` and `clearFilters` call `render()` (which silently re-points `cur`) without disarming. Search text, "High and Critical only" and Sort take the same path.
Fix: call `disarm()` in `render()` whenever `cur` changes (or store the armed item id and drop it if `cur !== armedId`), and only render the Confirm branch when `ROWS[cur].sev==='critical'`.

**M3. Focus falls to `body` after every exit from the empty/filter/error panels and after the status-band Retry.** All four files. UX-24 ("focus moves to the next row (never `body`)"), UX-23. REPRODUCED.
Evidence (`focus()` then `click()`, `document.activeElement` afterwards): "Show all" in the emptied-lane panel (round 5 feature) -> `BODY`; "Clear filters" -> `BODY`; first-load "Retry" -> `BODY`; "Show working (4)" -> `BODY` (mobile and desktop); band "Retry" in `?state=offline` and `?state=stalelong` -> `BODY`. "3 new" is the only band that restores focus (to the row).
Fix: after each of those handlers focus the first row title (or the lane chip/picker that owns the panel); for the band, focus the row or the strip count.

**M4. In the V2 modal and the V3 pane, pressing Approve, Deny or Skip drops focus to `body`; Esc afterwards cannot restore it.** V2 desktop `Enter`/Details modal; V3 desktop pane. UX-24, UX-25. REPRODUCED.
Evidence: V3 pane, focus Approve, click -> `BODY`; focus Skip, click -> `BODY` (V3 Next/Prev keep focus). V2 modal: Enter on a row opens the modal (focus on Close, correct), focus Approve, click -> `BODY`; then Esc closes the modal but focus stays `BODY` because the stored opener row was approved and is now `hidden` (`unlayer` only guards `!o.isConnected`, not a hidden or `display:none` opener). Cause: `renderDetail()` replaces the whole `[data-detail]` including the `.acts` box before `actsRender()` can read `document.activeElement` (the mobile tray lives outside `[data-detail]`, so it keeps focus; that is why mobile passes).
Fix: capture the focused `data-act` before `renderDetail()` (or render the action row outside the replaced node); in `unlayer`, fall back to the current row title when the opener is hidden.

**M5. After a Skip pressed inside the overlay detail, the Undo toast is covered and unreachable.** V2 desktop modal (every width); V3 desktop pane at 960 px and below. UX-13, UX-23. REPRODUCED.
Evidence: V2 modal, press Skip: toast "Skipped: Rework queue strip. 13 remaining. Undo" is `.snack.on` but inside `.dmain[inert]`, and `elementFromPoint` at the Undo button returns the modal's `.tbody`; `z` is ignored while the modal is open (`open.length` returns early; need stays 13). V3 pane overlay: toast rect x 89-509; pane covers from x 460 at 900 px (Undo button hit-test 90% -> terminal body), from x 200 at 640 and all of it at 520. The 6 s window runs while the operator is looking at the next item with no way to undo.
Fix: raise the toast above the modal/pane (z-index above 8, and keep it out of the inert subtree, e.g. a sibling of `.desk`'s children, or move it to the top-right of the overlay); allow `z` while the modal/pane is open.

**M6. The V3 pane below 961 px is `role=dialog aria-modal="true"` but nothing outside it is inert; 16 controls stay tabbable and operable.** V3 desktop at 900, 760, 640 px (`?pane=1`, or after Enter). UX-23, UX-29. REPRODUCED.
Evidence: only `.list` gets `inert`; tabbable outside the dialog: drawer (5), Auto-advance, Filter, More, all 7 lane chips, "? Shortcuts". A keyboard user can Tab out of the "modal", change lane or filter under it, and the pane content changes (render re-points `cur`). Screen readers honouring `aria-modal` hide that content, sighted keyboard users do not, so the two diverge. (V2 modal is correct: `layer()` makes every sibling inert.)
Fix: apply `inert` to `.dmain` children other than `.cols`/pane (or reuse `layer()` for the pane), and trap Tab.

## MINOR

**m1. A skip's Undo is silently discarded by the next action in the window.** All four files. UX-13 (Skip has Undo for 5 s or more). REPRODUCED.
Evidence: Skip item A (toast Undo), then Approve B within 6 s: toast becomes "Approval sent ... Close", `hist=null`, `z` does nothing; A can no longer be undone though 5 of its 6 seconds remain. Same for Skip A then Skip all informational: the new `hist` overwrites A's. The shared Undo (round 5) only merges consecutive skips.
Fix: keep a short Undo stack and show "Undo" for the latest skip until its own timer expires, or document that any other write ends the window.

**m2. The Filter sheet has no "Clear all".** All four files. UX-14 ("Clear all is one tap"). REPRODUCED (sheet DOM: Search, five switches, Sort, Done only). "Clear filters" exists only inside the no-match panel.
Fix: add a Clear all row (disabled when the count is 0) to the sheet footer.

**m3. V2 desktop dock cuts the two cues it exists for.** `v2-desktop.html`. REPRODUCED.
Evidence: the keyboard hint is clipped at every width up to 1600 (`scrollWidth 401`, `clientWidth` 318 at 1280/1440, 79 at 1041): "j/k move · Enter opens detail · a/d approve/deny · s ski…" loses "z undo" and "? help". The target line ("Acting on: Rework queue strip") is cut to 115 px at 761 ("Acting on: Rew…", screenshot s14), 154 at 800, 214 at 860; round 5's wrap only starts at 760. V3 `kbar` shows the whole hint at all widths.
Fix: let the hint wrap or drop to icons; wrap the dock at 900 instead of 760, or give `.tgt` a 200 px minimum.

**m4. A neighbour whose session ended has no state name: "Previous: undefined".** All four files. REPRODUCED.
Evidence: `?term=ended` then `j`: neighbour text "Next: Connecting · Previous: undefined", Previous `aria-label` "Previous item, terminal undefined", dot `<i class="undefined">`. `STN`, `DOTN` and `DOT` have no `ended` key. The note says dots reuse the pill's state names.
Fix: add `ended` ("Ended") to the three maps, with a distinct dot.

**m5. Tapping the dim area of the Answer sheet closes it and discards a typed reply, with no confirm.** All four files (`?ui=answerkb`). REPRODUCED (a dispatched click on the scrim closes the sheet while the textarea held "Use expand then contract"). Esc does the same (acceptable), a stray tap while the keyboard is open is not.
Fix: ignore scrim taps while the textarea has text, or confirm "Discard reply?".

**m6. Wrapped V2 dock separates Previous from Next.** `v2-desktop.html`. REPRODUCED (screenshot s11, measured).
Evidence: at 520-560 px the Next chevron sits alone on a second row; at 420-480 "Details" and Next share row 2 while Prev, Deny, Approve, Skip are on row 1. Dock height 129 px (16% of an 800 px window).
Fix: keep Prev/Next together on the target-line row or group them as a pair.

**m7. "Highest severity first" ranks "No severity" below Low.** All four files. UX-9 ("never Low"). REPRODUCED (order after switching sort: Critical, High, High, Medium x3, Low x8, then Plan review, Owner action, three Questions and "Run go test", the last an Approval).
Evidence of harm: an agent blocked on an unrecorded-severity Question or Approval sits after idle and Complete items.
Fix: sort unrecorded between High and Medium (or keep them grouped at the top as "unrated").

**m8. The row ask is cut at the tail, which for paths removes the filename; for Critical commands at 160-195 px it removes the target.** V2/V3 mobile list at 320 ("Edit: server/services/flagsvc/feature_fla..."), 260, 195, 160. REPRODUCED (`.l3` scrollHeight > clientHeight on 1 row at 260/320, 16-20 rows at 195/160; screenshots s07). Detail shows the full text.
Fix: middle-ellipsis for path/command asks, or keep the last segment visible.

**m9. `.acts` is a `div` with `aria-label="Actions for ..."` and no role.** V3 desktop pane and V2 desktop modal (axe `aria-prohibited-attr`, incomplete, 40 of 240 runs; `.acts [aria-label attribute is not well supported on a div with no valid role]`). REPRODUCED.
Fix: add `role="group"` (the mobile tray already has it).

**m10. With the V3 pane closed, `a`/`d`/`s` still click `display:none` buttons, and V2's modal ignores the same keys.** V3 desktop (and parity with V2). REPRODUCED.
Evidence: click the pane x, focus stays on the row, press `a`: toast "Approval sent: Rework queue strip" while no Approve control is visible anywhere (no dock, `kbar` is hints only). Note says "Actions exist in one place (the pane)", and a pointer user with the pane closed has no Approve at all. V2's modal does the opposite: j, k, a, d, s are ignored while it is open (VERIFIED: `j`,`a` left cur and need unchanged), though it shows Prev/Next and Approve.
Fix: make the shortcut handler require a visible target, and decide one rule for both variants.

**m11. The More menu stays open when focus leaves it.** All four files (REPRODUCED: focus the picker while `#menu` is open, `menu.hidden` stays false). It is a `role=menu`; Tab does not close it, so the open menu keeps covering rows.
Fix: close on `focusout` to outside or on Tab.

**m12. Failure messages are not announced (INFERRED from code).** `?state=actfail`: `l3b.innerHTML` set at load and no `live()`/`role=alert`; "Approve didn't send. Retry or skip." is also printed twice (row and tray line, screenshot s12).
Fix: call `live()` once, drop the duplicate in the tray.

## NIT

- **n1.** Grammar: row names read "1 minutes in queue" and "0 minutes" (Update dashboards, Backfill registry, `aria-label`); the filter live message reads "1 filters active."
- **n2.** Loading, empty, never and first-load frames show a stray dash: "– need you –", "0 need you –" (screenshots s04, s05). Hide the age part instead of printing "–".
- **n3.** V3 desktop `kbar`: "? Shortcuts" is left-aligned below 1041 px (hint hidden) and right-aligned above; at 961 px it looks detached (screenshot s15).
- **n4.** Lane names do not describe their content: "Plan" holds Owner action ("License header"), "Stuck" holds Error ("Bazel cutover step S3"); the empty-lane panel then says "No plan items" for a queue with owner actions. Rename to "Plan and owner" or "Decisions".
- **n5.** `Show working (4)` at 160 px overflows the frame by 6 px (measured L-5 R6); not a reflow failure elsewhere.
- **n6.** Desktop strip at 420 px truncates the one datum: "oldest 31…" (screenshot s11).
- **n7.** Filter switches are `<button role=switch>` whose content includes the "Off"/"On" text, so the name likely repeats the state (INFERRED).
- **n8.** Page note says pane width animates 180 ms; the pane toggles `display`, so only clamp changes transition (INFERRED). The 9 px terminal-state dots differ by a few pixels (filled vs half); words carry the meaning in the label and the "Next: Live · Previous: Live" line, so this is cosmetic.
- **n9.** At 1280 the selected-row scroll offset leaves a clipped half row under the chip bar in the first frame (screenshots s09, s10), unlike mobile.

## Classes checked with nothing real found

- Colour contrast: axe `color-contrast` zero violations in all 240 frames, both themes. The only `incomplete` items are glyph-only nodes (`▲ ■ ● ✕ ⋯`, tile letters) with text beside them. Computed the `.tp-snapshot` dashed border (#5b6b85 on #101521) at 3.4:1.
- Target size: no interactive control under 44x44 (disabled included) at 160-430 phone and 420-1440 desktop in any state tested; radio inputs are 24 px inside 48 px labels, `.title` links stretch over the row. No page-level horizontal overflow at any width (the lane chip row scrolls by design).
- Counts: strip, chips, picker, list `aria-label`, `Acting on ... N of M`, pane `n/m`, lane sum and Skip-all count agree in all 132 filter-mask x lane combinations (V2 mobile and V3 desktop); 4+3+2+4+1 = 14 and 14+6 = 20 hold; nav badge unfiltered by design.
- Rapid input (round 5 fixes verified): second `a` within 400 ms ignored, `a` after 450 ms accepted, `s` with `repeat:true` ignored, `s` 50 ms after a skip ignored; `a`, `d`, `s` do nothing while armed; Confirm ignores the first 500 ms; two skips share one Undo ("Skipped 2 items", Undo restores both and need returns 12 -> 14 correctly); `z` after the 6 s window does nothing.
- Emptied-lane panel (round 5): text "No question items. 11 need you in other lanes.", focus lands on Show all, Undo restores and clears it. Its exits are M3.
- V2 vs V3 parity: text of both frames matches in all 32 params except the V3 list frame having no tray (and the answer sheet host), as designed.
- Layout budgets: V2 mobile chrome 52 + 143 = 195 px (23%), V3 mobile 52 + 64; 6-7 rows visible at 390x844; 195x422 usable (about 2 rows) with the sheets, keyboard frame and menu readable.
- JS errors: none thrown in any scripted sequence.
- Page notes vs behaviour: offline set, stale thresholds, ended-session disables, Skip/Dismiss verbs, "sent" toasts without Undo, 0.5 s/0.4 s guards, keyboard map and measured heights (52/22/56/64, 96 px rows) all match. Exceptions: "Prev and Next stay" (true), "pane width 180 ms" (n8), "Tab stays inside" (true for V2 modal, false for the V3 overlay: M6).

## Verification of the latest round-5 changes

| Round-5 change | Held? |
|---|---|
| Rapid-input guards (repeat, 0.4 s settle) | Held; side effect M1 (focus fallback) and M4 (focus loss) are outside the guard. |
| Shared Undo for consecutive skips | Held for consecutive skips; m1 for mixed actions; M5 inside overlays. |
| "Show all" emptied-lane panel | Text and Undo held; focus after Show all is M3. |
| Fixed 36 px ask box | Held at 260-430 (0 clipped lines except the long path at 320/260, m8). |
| Status band label | Held (axe clean); band Retry focus is M3. |
| Wrapped V2 dock below 760 | Wrap works (no clip), but m3 (761-900 target line) and m6 (orphan chevron). |
| Inert terminal gallery | Held (no tab stops). |
| Nav badge unfiltered | Held as documented; not re-argued. |

## Screenshots (absolute paths)

All under `/tmp/claude-1000/s/549287872060/scratchpad/`:
- `s02-mobile-light.png`, `s03-mobile-dark.png`: V2/V3 mobile list and detail, light and dark.
- `s04-states-a.png`: offline, stalelong, new, loading (n2). `s05.png` is at `/tmp/claude-1000/s/s05.png`: empty, never, filtered, error (n2).
- `s06-layers.png`: filter sheet (m2), answer, answer with keyboard (m5), More menu.
- `s07-narrow.png`: 160/195/260/320 list and detail (m8).
- `s08-landscape.png`: 806x390 V2/V3.
- `s09-v2-desktop.png`, `s10-v3-desktop.png`: 1280 (m3, n9). `s11-desk-narrow.png`: 420/520 (m6, n6, M6). `s13-desk-layers.png`: filter popover, answer (800 px). `s14-v2d-700-761.png` (m3), `s15-v3d-961.png` (n3).
- `s12-mobile-states.png`: term failed, term ended, armed Critical, actfail (m12).
- `s16-zoom200.png`: 195x422 list, detail, offline, answer keyboard, filter, menu.
