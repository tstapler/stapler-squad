# R2 self-review: row anatomy and information (Task 2.3a)

> Round 2 fixes (ux-expert findings, variant E, honest severity, real sort order) are appended at the end. The density tables and the A/B/C/D descriptions below are the first-pass numbers and are superseded by the "Round 2 fixes" section.

Author: mockup worker, self-review only. The ux-expert review (Task 2.3b) is still to run. Mockups are static HTML built by `gen/build.py` from the committed R1 prototypes (`../r1-structure/v2-mobile.html`, `v3-desktop.html`), so R1's tokens, strip, tray, pane, focus manager, Undo stack and inert layers are inherited unchanged.

## What was built

| Variant | Hierarchy | Row height (phone) |
|---|---|---|
| A Reason-led | reason chip, severity, age / title / ask (2 lines) | 96 px |
| B Dense, severity rail | title, severity, age / reason word, ask (1 line); left rail pattern repeats severity | 56 px |
| C Ask-first | ask (2 lines, headline) / title (muted) / reason icon+label, severity, age | 104 px |
| D Age-first column | age over severity in a left column; reason chip, title / ask (2 lines) | 72 px |

Per variant: `x-mobile.html` (V2 shell, 390x844), `x-desktop.html` (V3 master-detail), `x-states.html` (state gallery, width ladder, dark theme, anatomy table). `index.html` has the density table and side-by-side samples. Toggles: `?snippet=0` (no AskSnippet, today's data), `?ann=0`, `?theme=dark`, `?state=offline|actfail|handled|loading` (R1 states).

## Measured density (gen/measure.mjs, static HTML)

Rows fully visible in the list box, 20-item sample (3 "new" rows hidden by R1 = 17 shown). Phone list box 649 px (844 - 52 strip - 79 tray - 64 BottomNav).

| Variant | 390x844 | 1440x900 V3 (pane open) | 1024x768 V3 (pane open) | 1440x900 pane closed (wide rows) |
|---|---|---|---|---|
| A | 6 | 6 | 6 | 12 |
| B | 11 | 11 | 10 | 13 |
| C | 6 | 6 | 5 | 11 |
| D | 9 | 8 | 8 | 12 |

All four meet UX-2 (>= 5 rows, each >= 44 px as one target; min measured row height 48 px). C drops to exactly 5 at 1024x768.

## Checks run (gen/check.mjs, gen/check-kb.mjs)

All 4 variants x light/dark x: mobile at 160/195/260/320/360/390/430, desktop at 700/960/1024/1440, states page at 1300 and 390, `?snippet=0`, index: axe-core (wcag2a/2aa/21a/21aa/22aa) zero violations; no page horizontal scroll; no row child outside its row and kind/severity/age never clipped; every row >= 44 px with a stretched link; kind-border and rail non-text contrast >= 3:1. Keyboard (390 and 1440): one roving tab stop, j/k moves selection, Tab leaves the list, Enter opens the pane and Escape returns focus to the row (desktop), tapping a row retargets the tray (mobile), inline "Already handled" and "Approve didn't send" are exposed to AT. The accessibility tree of the list is `list > listitem > link` only (ariaSnapshot), with the full composed name on the link. No console errors.

## Findings, fixed during iteration

1. Static pages clipped a path-like ask to "Edit:..." (one-line clamp broke after the space). Fixed: static pages now run the same middle-ellipsis fit R1 uses.
2. C wide layout showed 2-line asks (specificity of a variant rule). Fixed.
3. C left a blank band when the ask was one line. Fixed (ask aligns to the title).
4. Gallery scroll wrappers were not keyboard reachable (axe `scrollable-region-focusable`). Fixed (tabindex + region label).
5. D severity token was 11 px; raised to 12 px. Index dark samples used light tokens (missing dark variables); fixed.
6. Row text duplication for screen readers: visual children are `aria-hidden`; the inline-state message is un-hidden by a MutationObserver when R1 JS swaps it in.

## Open issues (honest)

- Ask annotation uses a dagger (U+2021) at the start of the text plus a legend, not the literal words on each row, to keep rows measurable. The words appear in the legend, states page section 4 and the anatomy table.
- B and D show the short token "? No severity" (UX-9 allows it on dense rows; full text is in the accessible name). A and C show the literal "Severity not recorded". The owner should say whether the short form is acceptable.
- B truncates a title at about 25 characters on a 390 px phone (title shares line 1 with severity and age); D at about 22. A and C give the title a full line.
- Working and Ended rows exist only in the states page. In the interactive pages the Working lane is still R1's simple list, and the sample has no Ended item (R1 counters are hard-coded to 20 items).
- The sample AskSnippet texts are invented examples of what Story 4.2 might supply; none of them exists in `ReviewItem` today. Without 4.2 the rows show the detector pattern label (see `?snippet=0`); C then falls back to a title-led layout, B/A/D just show the label.
- Approval ask source: `metadata.tool_input_command` / `tool_input_file` are from measurements.md; a tool-name prefix ("Bash:") is not listed there and needs confirming.
- Wide layout (list >= 700 px: pane closed, or desktop under 960 px) is single-line at 48-56 px; the pane-open desktop list (about 430-580 px) uses the phone layouts, so desktop density equals phone density there.
- Landscape phone and 200% text size were not separately exercised (the 160-260 px container ladder is a proxy for zoom).
- No real ux-expert, owner read-through (H2 "name the ask for 2 reason types" in 5 seconds) or H9 confirmation yet.

## UNVERIFIED

forced-colors rendering (rules written, not viewed), real touch and thumb reach, screen readers (VoiceOver, TalkBack, NVDA; only Chrome's accessibility tree was read), safe-area insets on a notched device, Firefox/Safari (Chrome only), the live app.


## Round 2 fixes (response to `review-ux-expert.md`: 0 BLOCKER, 5 MAJOR, 8 MINOR, 4 NIT)

Everything below is regenerated by `gen/build.py` (+ `gen/r2css.py`); all 15 interactive/states pages and `index.html` were rebuilt. Labels: VERIFIED = opened or run this session.

### Finding-to-fix map

| Finding | Fix | Where to see it |
|---|---|---|
| M1 severity without a source | Sample now carries severity only on hook-backed approvals (Critical, High, Medium) plus one approval with empty `risk_level`; every other row reads "Severity not recorded" (A/C/E literal text and a dotted "?" icon; B/D short token "? No severity", full text in the accessible name). Citations re-read this session: `session/review_queue_poller.go:1079` (`setIfNonEmpty(... "risk_level" ...)` inside the pending-hook-approval enrichment, `:1069` writes `pending_approval_id`) and `ReviewQueuePanel.tsx:1144-1146` (`SeverityBadge` rendered only under `metadata["pending_approval_id"]`) VERIFIED. `?sev=future` re-applies the invented severities under a red "HYPOTHETICAL" caption; states page section 2 shows hypothetical Medium/High/Low cells. B's rail is redesigned: it now encodes the reason (solid = needs a decision, striped = stuck/error, dotted = informational, reason colour) and turns solid red 14 px wide for Critical, so it is no longer mostly empty. D's unrecorded token is muted and the column is wider in compact mode; E keeps the literal text in its left column. | any page; `?sev=future` |
| M2 B middle-truncates commands | Middle ellipsis removed everywhere (R1 `fitAsks` disabled, static-page fit script deleted): every ask ends with an end ellipsis, so verb, flags and first arguments always show. B approval rows are 78 px with a 2-line command; rule stated in the anatomy table. With the desktop pane open B approvals drop to one line (the pane shows the full command beside the list). Checked at 390, 360, 320 (see "Checks"). | `b-mobile.html`, `b-states.html` section 3 and 8 |
| M3 C headline generic | C is ask-led only where the ask decides (approvals always; question/idle/error/complete/uncommitted only when AskSnippet exists); every other row (stuck, plan, owner, and all fallbacks with `?snippet=0`) is title-led. No generic string is ever the headline. Cost, stated honestly: two layouts in one list, so the title position varies between rows. Kept as a lane-specific option, not recommended for phone. | `c-mobile.html` (compare `?snippet=0`) |
| M4 pane-open density | Compact pane-open rows (desktop shell, detail pane open, at any list width): ask drops to one line; A 96 to 76 px, B 56, C 104 to 80, D 72 to 58, E 76 to 64. The desktop frame is now the true viewport (`100dvh`, full width) instead of a fixed 1280x800 box. New finding: at a true 1440 px viewport the list beside the pane is 726 px (the pane is `clamp(420px,52%,640px)`), not 579 px; 579 px is the 1280 viewport. Numbers in the density table below. | `*-desktop.html` |
| M5 urgency position / sort | The mockups now state and use the app's real default sort: severity first (`ReviewQueuePanel.tsx:172-177` default `severity`, comparator `:596`), Not recorded ranks with High (`web-app/src/lib/sessions/riskLevel.ts:8-16`), "needs you" tier before informational (R1 strip). **Oldest first inside equal severity is PROPOSED** (today's tie-break is the natural queue order; not verified). A caption line inside every list frame says "Severity first, then oldest". The Critical approval is row 1 in every variant (it was row 8 under the old oldest-first sample) and fully visible. | caption line; `index.html` |
| Hybrid variant E | Added `e-mobile/desktop/states.html`: D's age column (16 px bold) with A's literal "Severity not recorded" under it, the reason chip leading the ask text (indent), full-width bold title, 76 px (64 px pane open). | `e-*.html` |
| m1 today's text | Stale rows use the real string. Correction to the review: `detection.FormatDuration` (`session/detection/idle.go:444-455`) prints "31m 12s" / "5h 12m", not a Go `Duration.String()` "432h0m0s"; the states page now shows "No activity for 432h 0m - session may be stuck or waiting" (VERIFIED by reading the function). | all pages |
| m2 internal ids | "(approve_plan)" and "(guidance request)" removed from asks and from the detail-pane text; rows read "Plan awaiting approval" and "Waiting for your decision" (`web-app/src/app/review-queue/page.tsx:334,356` VERIFIED). | all pages |
| m3 stuck repeats age | Stale rows clamp to one line (the generic tail is cut first); the age column still shows time in queue. Source-a-better-line (what the agent last did) is a Story 4.x idea with no data source today. | stuck rows |
| m4 small type | Reason chip 13 px (was 12), severity 13 px, age 14 px minimum (A/B/C), 16 px bold in D/E, C's icon letter 12 px (was 11). Exception, justified: D's "No severity" token is 12 px because it must fit a 76 px column on one line. | CSS |
| m5 B underline / title | B's reason is a bordered chip, not an underlined word; the underline patterns are gone (the rail carries the reason pattern). The B title still shares line 1 with the severity token (about 26 characters at 390 px, was about 24); **not fixed further**, B is not the lead. B's wide-table column widths are unchanged (declined: only matters for B, and at 1440 pane-closed the title shows in full). | `b-*.html` |
| m6 legend outside frame | A caption inside every list frame: "Severity first, then oldest · ‡ needs AskSnippet (Story 4.2)"; the words also appear on every page legend and states section 1/4 and the anatomy table. The caption costs 22 px of list height and is included in every density number. | list frame |
| m7 link semantics | Rows are `<button type="button">` (stretched, one roving tab stop) instead of `<a href="#detail">`; R1 JS needed no change (it selects by `.title`). Accessible name order is now reason, severity, age, then title and ask ("Approval, High severity, 14 minutes in queue: Rework queue strip. Bash: ..."), UX-30's order. Open for Story 4.6: selection is still `aria-current` (R1 behaviour); decide `aria-current` vs `aria-pressed` vs a listbox `option`. | anatomy table |
| m8 "No severity" in D | Kept the short token (UX-9 allows it) but muted, with a dotted-circle "?" glyph; the plan AC's literal text is met only by A, C and E, so the UX-9 amendment still needs an explicit owner decision. | `d-*.html` |
| n1 "?" glyph clash | Unrecorded severity uses a "?" inside a dotted circle; the Question reason uses the letter "Q" (C) or chip text, so the symbols no longer coincide. Plan/Owner age emphasis in D/E is the same as other rows (not changed; age is the uniform sort key). | rows |
| n2 B rail noise | Dash/dot-by-severity patterns replaced by 3 reason patterns at 8 px; Critical keeps the solid red. | `b-*.html` |
| n3 default selection | Row 1 (the Critical approval) is now selected by default because the data order matches the default sort. | mobile pages |
| n4 title first in wide table | **Declined**: the wide table (pane closed, list at least 700 px) already shows full titles at 1440 (`d-1440-e-closed.png`, `d-1440-a-closed.png`); at 1024 pane-closed the ask is cut at its end, which is acceptable because the pane is one click away. Column order was left unchanged. | |

### New density table (rows fully visible, row bottom inside the list box; measured by `gen/measure.mjs`, includes the 22 px caption)

| Variant | Phone 390x844 (full / +partial) | 360x780 | 320x640 | 1440x900 pane open (list 726 px) | 1280x800 pane open (579 px) | 1024x768 pane open (456 px) | 1440x900 pane closed | 1024x768 pane closed |
|---|---|---|---|---|---|---|---|---|
| A | 6 / 7 | 5 | 4 | 9 | 8 | 7 | 13 | 11 |
| B | 10 / 11 | 9 | 6 | 12 | 11 | 10 | 15 | 12 |
| C | 6 / 7 | 5 | 4 | 9 | 7 | 7 | 12 | 10 |
| D | 8 / 9 | 7 | 5 | 12 | 10 | 10 | 13 | 11 |
| E | 8 / 9 | 7 | 5 | 11 | 9 | 9 | 13 | 11 |

Phone UX-2 (at least 5 rows at 390x844) holds for all five. Below 390 px the tall variants fall to 4 at 320x640 (a 640 px tall viewport, so the table partly measures height, not width). Without the 22 px caption each phone count is 0 or 1 higher (649 px list: A 6, B 10-11, C 6, D 9, E 8).

### Where the Critical approval lands (default sort)

Row 1 of the shown list in A, B, C, D and E (fully visible on every phone and desktop frame). For contrast: oldest-first put it at row 8. Two honest side effects of today's ranking, not mock artefacts: the High approval ("Rework queue strip", 14m) is row 7 because six older Not-recorded rows tie with High, and the Medium approval ("Add review_queue flags") is row 14, below every Not-recorded row, because Not recorded ranks above Medium (fail-safe, `riskLevel.ts`). The owner may want a reason-aware tie-break (approvals before stale rows).

### Checks (all run this session)

See the "Round 2 fix verification" block in `decision.md` for the final numbers.
