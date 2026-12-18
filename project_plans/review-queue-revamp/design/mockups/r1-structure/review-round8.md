# Round 8 review: V2/V3 mobile and desktop mockups (final verification)

Scope: `v2-mobile.html`, `v2-desktop.html`, `v3-mobile.html`, `v3-desktop.html` at HEAD 06911e502 (V1 out of scope). Findings were formed from rendered output, axe, geometry measurements and a random-walk fuzz first; `review-round7.md` and `review.md` were read afterwards to confirm fixes held and nothing below re-raises an owner decision.

Counts: BLOCKER 0, MAJOR 0, MINOR 0, NIT 2.

The mockups are clean for every behavioural, accessibility and layout class tested. The two NITs are a count label that is only wrong inside a lane and a stale round label.

## Method and results

Tooling note: the stapler browser MCP was not used. The same Chrome (`/opt/google/chrome/chrome`) was driven directly with Playwright (from `tests/e2e/node_modules`), which allows a virtual clock. Scripts: `/tmp/claude-1000/s/549287872060/scratchpad/r8/fuzz.mjs`, `audit.mjs`, `nar.mjs`, `shots.mjs`, `s2.mjs`.

- **Fuzz.** Seeds 5000-5199 and 5200-5399 (fresh; earlier rounds used 1000-4149). 4 files x 400 sequences x 40 steps = 64,000 steps (16,000 per file). Playwright virtual clock (`page.clock`), so 6.5 s toast expiry, 400 ms settle and 500 ms arm windows fire deterministically. Each sequence starts from a random `state` (none, offline, stale, stalelong, new, handled, actfail, empty, filtered), `term` (ready, failed, connecting, ended) and theme, at a random width (mobile 320/360/390/430; desktop 420/700/959/961/1100/1440). Steps: click any visible control (focusing it first, as a real pointer does), keys (j k arrows [ ] a d s z Enter Esc ?, 20% as 5x held `repeat` events), search typing, answer-sheet radio/text/send/cancel (directed branch, 31-68 answer-sheet interactions per file), lane/chip/sort/filter changes, overlays, Undo, resizes across 960 px (150-182 per file), forced focus. Undo checks per file: 257-335 real Undo actions.
  Invariants after every step and again after advancing the clock 60-6560 ms: no JS error; focus never on `body` once a control has had focus while an enabled control is visible; focus never on a hidden element; no `[inert]` element outside the load-time static gallery when no overlay is open; list aria-label count matches visible rows (All lane); pick-label count and `n/N` position match visible rows; at most one `aria-current`; armed Confirm only on the current Critical row and its label names that row; Undo of a single skip leaves that row visible and `aria-current`; no identical live-region text twice within one step.
  Results: **zero hits** for every invariant except `list-aria-lane` (n1 below, a deterministic consequence of lane scoping). Zero JS errors. Zero focus-body (the V3 desktop 960 px pane-close path from round 7 held), zero inert traps, zero Undo failures, zero duplicate announcements.
  Harness artifacts I dropped, not defects: the static `inert` example gallery (`.tgal`), synthetic `el.click()` on a radio while a hidden textarea had focus (a real click moves focus to the radio), and repeated same-text announcements from two separate steps.
- **axe-core 4.x**, copy from the website worktree, 950 ms wait after load. 4 files x 30 states/layers/terminal variants (default, offline, stale, stalelong, new, loading, error, empty, never, filtered, handled, actfail, vanished, answer sheet, answer+keyboard, filter, lanes, more, skip-all, help, term connecting/failed/ended/snapshot, toast, Critical row, no selection, next loading, pane, modal) x light/dark x widths (mobile 320/360/390/430/844x390; desktop 420/700/959/961/1100/1440) = about 330 page loads per file. **Zero violations in both desktop files; zero in both mobile files except `page-has-heading-one`, which only appears because `solo=fl` hides the header that holds the page `<h1>`** (not a mockup defect). Zero `color-contrast`, zero `target-size`. Extra pass at 160/195/260/375 px, list and detail frames, 8 states each: zero violations, zero document overflow, zero controls outside their frame.
- **Targets.** Every product control (buttons, chips, menu items, tray, nav) is >= 44x44. Rows are tapped as a whole (96 px tall); the 20 px `a.title` is only the focus anchor. Sub-44 elements seen are the answer-sheet radio glyphs (24x24 inside a full-width label row of 44 px+) and the Live/dark theme links in the page-notes state index (38-42 x 44, mockup apparatus, not product).
- **Layout.** No horizontal overflow at 160, 195, 260, 320, 360, 375, 390, 430, 844x390 or desktop 420-1440. Round 7 fixes verified visually: V2 at 160 px tray is a 2-column layout (Prev/Next on one row, Deny/Approve, Skip full width); V2 landscape target line reads "Acting on: Rework qu... - 6 of 20 in All" (title truncated, count kept); V3 pane close at 960 and Undo reveal held in fuzz.
- **Page notes vs behaviour.** Measured: V2 mobile strip 52 px, tray 79 px (22 px target line + 56 px buttons + border), BottomNav 64 px; V3 mobile list strip 52 px, no tray, BottomNav 64 px. These match the notes. Text diff of V2 vs V3 shows only the intended differences (titles, notes, and in desktop the detail pane markup); the page script is the same size and behaves identically.
- **Copy/capitalisation.** Consistent sentence case across both versions ("Skip all informational", "Show working (4)", "Undo skip", "Needs connection"); no mismatch found between V2 and V3.

## Findings

**n1. NIT: when a lane is selected the list's accessible name still counts the whole queue.** All four files. REPRODUCED (deterministic; fuzz flagged it on every lane change, e.g. seed 5200 step 8, V2 desktop: chip "Approval 4" selected, list `aria-label` "Review queue, 20 items: ..." with 4 rows).
Evidence: `counts()` builds the label from `shown()`, which ignores the lane, while the visible `li` set is lane-filtered. With Question selected on V2 mobile the label reads "Review queue, 16 items: 11 need you, 5 informational" above 3 rows. A screen reader announces the overriding name, not the real count. This is the same family as the sanctioned review.md NIT (14 vs 20) but a separate cause: that one is need-you vs all, this one is lane scope.
Fix: in `counts()` compute `all`/`need` for the label from the lane-filtered visible rows (`byl[lane]`), or name the lane: "Review queue, Question lane, 3 items".

**n2. NIT: all four pages still say "round 6" in the header and h1.** `<h1>R1 V2 mobile 390x844 (round 6)</h1>` and the subtitle "Round 6. State, layer and terminal variants..." (same for V3 and both desktops) after R7 fixes landed. REPRODUCED (visible at the top of every desktop shot and in `grep -o "round [0-9]"`). Fix: bump to round 8 or drop the round number so the owner is not told they are reviewing an older iteration.

## Non-findings checked

- "needs AskSnippet" chips are the sanctioned placeholder (UX-8).
- V3 mobile list has no tray by design; V2 mobile and V2 desktop dock actions on the list.
- No re-raise of any "Decisions for the owner" item.
- Classes with zero findings: BLOCKER, MAJOR, MINOR, axe/WCAG AA, contrast (both themes), target size, overflow, focus return and focus-never-on-body, inert traps, Undo restore and reveal, armed Critical, count consistency (All lane), duplicate announcements, JS errors.

## V2 vs V3 trade-offs (fair summary)

Measured at 390x844, light, default state, 96 px rows:

| | V2 mobile | V3 mobile |
|---|---|---|
| Top chrome | 52 px strip | 52 px strip |
| Bottom chrome on list | 79 px action tray (22 px target line + 56 px buttons) + 64 px BottomNav = 143 px | 64 px BottomNav only |
| Total list chrome | 195 px = 23.1% of 844 | 116 px = 13.7% |
| List viewport | 649 px | 728 px |
| Rows above the fold | 6 full + 1 partial | 7 full + 1 partial |
| Same at 360x740 / 320x640 | 5 / 4 full | 6 / 5 full |
| 844x390 landscape | 3 full rows (list 292 px) | 4 full rows (list 345 px) |
| Acting on a row | From the list: Deny/Approve/Skip, Prev/Next, Details in the tray; no extra tap | Tap row, then full-screen detail (header 56 px + tray 56 px + nav 64 px); one extra tap and a back step per item |
| Terminal | Only after Details (detail frame, same as V3) | Only in the detail frame; neighbour state shown as "Next: Live - Previous: Live" |
| Target line ("Acting on: X - 6 of 20 in All") | Always visible on the list, guards against acting on the wrong row | Not needed on the list; the detail header names the item |

Mobile: V2 trades about 9.4 points of screen (one row, one row in landscape) for approving or skipping without leaving the list, which suits fast triage of approvals; V3 gives denser scanning and a cleaner list but every action costs a detail open. Prev/Next with preloaded terminals is only reachable from the detail frame in both, so V3 users stay inside the detail view while stepping, V2 users step on the list.

| | V2 desktop (1440x900, frame 1280x800) | V3 desktop |
|---|---|---|
| Layout | Full-width list, 64 px docked action bar naming its target, hints at right | Master-detail: list left (about 580 px), pane right |
| Rows above the fold | 6 full + 1 partial (list 626 px) | 6 full + 1 partial (list 645 px) |
| Terminal | Hidden until Enter/Details opens a modal | Visible beside the list for the selected item, with neighbour terminal state ("Next: Live - Previous: Live") |
| Actions | Dock, always acts on the selected row; also in modal | Only in the pane (Deny/Approve/Skip, Prev/Next, close x) |
| Narrow (<= 960 px) | Same dock | Pane becomes a modal dialog; closing it returns focus to the row (verified) |
| Cost | Row text spans 1100 px, eye travel to the right-hand bar; terminal needs an open | List text wraps at about 580 px; pane can be closed to reclaim width |

Desktop: V3 shows the terminal and the ask together without leaving the list, which is the stated goal of preloading neighbours (instant prev/next with visible state). V2 keeps a denser one-column scan but hides the terminal behind a modal.

Both versions share one script (identical behaviour, focus and announcements), so the choice is layout only; neither has a behavioural or accessibility defect found in this round.

## Artifacts

All under `/tmp/claude-1000/s/549287872060/scratchpad/r8/`: `v2-m390.png`, `v3-m390.png`, `v2-d1440.png`, `v3-d1440.png`, `v2-m160.png`, `v2-land.png`, `v3-land.png`, `sheet.png` (24 states, both versions), `metrics.json`, `fuzz` results `out-*.json` / `out2-*.json`, axe/target results `audit-*.html.json`.
