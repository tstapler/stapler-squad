# R2 self-review: row anatomy and information (Task 2.3a)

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
