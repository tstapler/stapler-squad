# R2 ux-expert review: row anatomy (Task 2.3b)

Reviewer: unanchored UX/accessibility reviewer. Date 2026-12-17. Findings were formed from rendered output (Playwright, `/opt/google/chrome/chrome`, pages served by `python3 -I -m http.server` on 127.0.0.1:62879) BEFORE reading `review.md` and `decision.md`; section 6 then checks their claims. Screenshots and scripts: `/tmp/claude-1000/s/549287872060/scratchpad/r2rev/`.

Labels: REPRODUCED = seen in a render or measured this session; INFERRED = reasoned from code or from a render at another width; UNVERIFIED = not exercised.

## 0. Verdict in brief

- Counts: BLOCKER 0, MAJOR 5, MINOR 8, NIT 4.
- All four variants pass the Story 2.3 mechanical ACs (rows >= 44 px as one target, >= 5 rows on 390x844, fixed height with clamp, no Low for unknown severity, zero axe violations, no overflow, one roving tab stop). Their own density and axe claims reproduce.
- The problems are about data honesty and what the row can safely say, not about layout mechanics: the sample gives severity to rows that have no severity source today (M1), B's middle ellipsis can hide `--force` in an approval command (M2), C's headline is generic on most non-approval rows (M3), and the picked desktop shell (pane open) makes A and C only 6 rows (M4).
- Recommendation (section 7): D as the single anatomy, after fixing M1 in the sample; A is the conservative alternative. I do not fully endorse their recommendation of A (section 6).

## 1. Method

1. Rendered every `x-mobile.html` at 390x844 (light and dark, touch), `x-desktop.html` at 1440x900 (pane open and closed) and 1024x768, and `x-states.html` at 1440 (section screenshots).
2. Read the list accessibility tree with `ariaSnapshot()`, computed font sizes, hit targets (`elementFromPoint` at row corners), tab stops, and a keyboard run (Tab, j, j, Enter, Escape) per variant.
3. axe-core 4.x (`/tmp/claude-1000/s/549287872060/scratchpad/axe.min.js`) on 8 interactive pages x 14 query states x light/dark (112 loads) plus 4 states pages x 2 themes. Horizontal overflow checked in the same run.
4. Checked data sources against code: `web-app/src/components/sessions/ReviewQueuePanel.tsx:1136-1146`, `session/review_queue_poller.go:1067-1080`, `design/measurements.md` section 2, `web-app/src/app/review-queue/page.tsx:334,356`.

## 2. Density re-measurement (REPRODUCED)

"Full" = row bottom inside the list box. Phone list box is 649 px (123 to 772 for the 96/104 px variants). Counts come from the rendered pages, not from `gen/measure.mjs`.

| Variant | Row px (phone) | 390x844 full / partial | 1440x900 pane open | 1440x900 pane closed | 1024x768 pane open | 1024x768 pane closed |
|---|---|---|---|---|---|---|
| A | 96 | 6 / 7 | 6 | 12 (52 px rows) | 6 | 11 |
| B | 56 | 11 / 12 | 11 | 13 (48 px) | 10 | 12 |
| C | 104 | 6 / 7 | 6 | 11 (56 px) | 5 | 10 |
| D | 72 | 9 / 10 | 8 | 12 (52 px) | 8 | 11 |

Caveats:
- The desktop mockup frame is a fixed 1280x800 box (list box 147 to 792) at any viewport at or above 1280, so "1440x900" is really an 800 px frame. In a real 900 px window the list box is about 100 px taller, so every pane-open number rises by about 1 row (A/C), 2 (B), 1-2 (D). INFERRED from frame size; not rendered at 900 px tall.
- With the pane open the list is 579 px wide (456 px at 1024) and uses the phone anatomy. The pane-closed wide layout is a different, single-line table. The picked R1 shell (V3) runs pane-open as its main mode, so the first four columns of the table are the numbers that matter on desktop.
- All rows measured are at least 48 px tall (B and D wide layouts). No row is below 44 px.

## 3. Findings

### MAJOR

**M1. Severity values on non-approval rows have no data source (all variants, interactive pages and states pages). REPRODUCED (render) + code check.**
- Evidence: in the sample, 11 of 23 rows carry Low/Medium/High that no code produces: Stuck x3 (Medium, Medium, Low), Error x1 (High), Idle x3 (Low), Complete x3 (Low), Uncommitted x1 (Low). `risk_level` is written only from a hook-backed approval (`session/review_queue_poller.go:1079`, inside the pending-approval enrichment block) and the panel renders `SeverityBadge` only when `metadata.pending_approval_id` exists (`ReviewQueuePanel.tsx:1144-1146`). `research/features.md:62` says the same ("pending approval"). So in the live app every Stuck, Idle, Error, Complete, Uncommitted, Question, Plan and Owner row would read "? Severity not recorded".
- Why it matters: the mockups present severity as a discriminating signal on most rows. B's severity rail, D's age-over-severity column and the high/medium/low glyph variety in A and C all look richer than the product will be. With real data roughly 4 of 23 rows have a severity, so B's rail is blank on the rest and D's left column is mostly "?" over "No severity". The owner is choosing between variants on a distribution that does not exist. It also contradicts the ADR-001 spirit (never imply a severity that was not recorded) that P5 cites.
- Fix: re-render the sample with severity only on hook-backed approvals (Critical, High, Medium, and one with empty `risk_level`), "not recorded" everywhere else, and re-measure the scan test. If the owner wants urgency for stuck/error rows, that is new backend work (a derived severity) and should be a separate Story, not implied by a row mockup. Rank the variants again afterwards (section 7 does this qualitatively).

**M2. B truncates approval commands with a middle ellipsis that can hide `--force` (b-mobile, b-states section 7). REPRODUCED.**
- Evidence: at 390 px the selected approval row reads `Bash: git push --f...ase origin feat/queue-strip`; at 360 px `git push -... origin feat/queue-strip`; at 430 px `--forc...-lease`; at 320 px `git pus...in feat/queue-strip`. (b-states section 7, 390 and 360 columns; also `b-mobile.html` first screen.) The full text exists only in the link's accessible name and the detail pane.
- Why it matters: on the V2 phone shell the tray acts on the selected row ("Acting on: Rework queue strip") without opening the detail, so the row line is often the only ask the operator sees before tapping Approve. A force push is exactly the case where the flags decide. A and D show the full command on up to 2 lines at 390 px; C also does.
- Fix: never middle-ellipsize an approval command. Either allow 2 lines for approval rows only (breaks B's uniform 56 px) or keep the head up to and including the flags and ellipsize the path tail. The same rule applies to the Bash `rm -rf node...dules/.cache web-app/dist` row (head kept, tail kept, middle cut is acceptable there only because `rm -rf` is visible; still prefer head-weighted).
- Also: at 1024 pane-closed A and B cut the command at the end (`...origin feat/queu...`), which is acceptable only because the pane is a click away on desktop.

**M3. C's headline is the generic ask on most rows, and the session title drops to 14 px grey (c-mobile, `?snippet=0`). REPRODUCED.**
- Evidence: with today's data (`c-mobile.html?snippet=0`) the first screen shows three near-identical bold headlines "No activity for 31 min. Session may be stuck or waiting." / "...28 min..." / "...18 min..." and "Waiting for explicit user input" on every Question row; the only identifier is the grey 14 px title line below. The first screen shows 6 rows. Stuck, Plan and Owner rows are not covered by Story 4.2 (the ask is the same string even with a snippet), so C's weakness persists after 4.2 for those lanes. The five-second test on a 300 px-wide downscale (cs-small.png) cannot answer "which session is this" in C without reading the grey line.
- Fix: do not choose C for the phone. If its "decide from the ask" idea is wanted, apply it to approval and question rows only and keep the title bold for the rest (that is A with a different order).

**M4. With the pane open (the main V3 mode) A and C show only 6 rows, C only 5 at 1024x768. REPRODUCED.**
- Evidence: section 2 table. A list of 20 needs 3+ screens of scrolling while j/k stepping with the pane open; B shows 11 and D 8. Desktop pane-closed density is a non-issue (11 to 13 rows for all).
- Why it matters: H7 (master-detail beats modal for stepping) is only valid if the list stays scannable beside the pane. 96/104 px rows spend 58 px of a 579 px column on a reason chip line that could share a line with the title.
- Fix: if A is chosen, give desktop a 72 px row (D-like) or move the chip onto the title line at widths of 600 px or less.

**M5. The most urgent item is not on the first phone screen in A and C. REPRODUCED.**
- Evidence: sample sort is oldest first, so five Stuck/Plan/Owner rows precede the Critical approval ("Clean build cache", `rm -rf ...`), which is row 8 of 20. B (11 rows) and D (9 rows) show it on the first screen; A and C (6 rows) do not. B's rail and D's red "Critical" make it stand out; A and C do not carry urgency in their first screen at all.
- Why it matters: "how urgent" fails the five-second scan on the two taller variants.
- Fix: this is partly a sort or lane decision outside R2 (state the sort order explicitly in R3, for example needs-decision first, then severity, then age), but any variant chosen should be re-rendered with that sort so the scan test is honest.

### MINOR

**m1. The "today" fallback in the interactive pages is nicer than today's data (all variants). REPRODUCED.** `?snippet=0` shows "No activity for 31 min. Session may be stuck or waiting." The real string is `No activity for %s - session may be stuck or waiting` with a Go duration (`design/measurements.md` section 2, `review_queue_determiner.go:313-314`), and `a-states.html` section 3 correctly shows "No activity for 432h0m0s - session may be stuck or waiting". Two renderings of the same row disagree. Fix: show the real string in `?snippet=0`, and list "format Go duration" as a Story 4.x item.

**m2. Internal ids leak into two ask lines. REPRODUCED + code check.** "Plan awaiting approval (approve_plan)" and "Waiting for your decision (guidance request)". The current page shows only "Plan awaiting approval" and "Waiting for your decision" (`web-app/src/app/review-queue/page.tsx:334,356`); the parentheticals are invented and are not marked with the dagger. Fix: drop them.

**m3. Stuck rows spend two lines repeating the age (A, C, D). REPRODUCED.** "31m" and "No activity for 31 min" say the same thing, and "Session may be stuck or waiting" is not an ask. Three of the first five rows look the same. Fix: one line for `stale` rows ("Idle for 31 min"), or source what the agent last did; give the saved line back to the density budget.

**m4. Triage metadata is 11-12 px (A, B, C; D raises only the age). REPRODUCED.** Reason label 12 px bold, severity word 12 px/600, age 12 px/400 (age is also the lightest text); C's reason glyph is 11 px. On a phone at arm's length the three facts the owner needs most (reason, severity, age) are the smallest text on the row. Fix: 13 px minimum for severity word and age; D's 16 px bold age is the right model.

**m5. B's reason word is underlined text, which looks like a link next to the underlined selected title; the Idle/Complete/Uncommitted underline styles are almost indistinguishable (b-states section 1). REPRODUCED.** Text carries the reason so this is not a WCAG failure, but the underline competes with the selected-row title underline and invites taps on a non-link. B's title is also cut at about 24 characters on 390 px (title shares the line with severity and age), and at 1024 pane-closed B's title column is about 130 px while the ask column has spare room (`Add review_queue ...`, `Pick migration stra...`). Fix: use a chip border like A/D for the reason, and give the title column the slack.

**m6. The rows do not carry the words "needs AskSnippet" (all variants). REPRODUCED.** Plan 2.3 AC says rows needing absent data are marked "needs AskSnippet". The mockups use a dagger (U+2021) plus a legend that sits below the phone frame, so a reader of the phone screenshot alone sees an unexplained glyph. `review.md` says this honestly. Fix: print the words once under the list in the frame, or add a tooltip-style legend line inside the phone frame.

**m7. Row semantics (inherited from R1, reported once). REPRODUCED.** Each row is `list > listitem > link(href="#detail")`, with a stretched `::after` link covering the row (the corner probe hits `A.title` at all four corners and the centre). `ux.md` S5 and UX-30 call for a roving tab stop of row buttons. The link role announces navigation but the action only selects. Accessible names run 110-160 characters, ordered reason, title, ask, severity, age (e.g. "Stuck: Refactor streamhub. No activity for 31 min. Session may be stuck or waiting. Medium severity. 31 minutes in queue."). No duplication was found: visual children are `aria-hidden`, and B's hidden full-ask span sits inside an `aria-hidden` parent. Fix (R3 or implementation): `role="button"` with `aria-current` or `aria-pressed`, and put severity and age before the ask so the urgent facts are heard first (UX-30's example order).

**m8. Short token "? No severity" (B, D) is legitimate under UX-9 but costs D its layout. REPRODUCED.** UX-9 permits it on dense rows, and the accessible name carries "Severity not recorded". In D it is stacked as "?" over "No severity" in the 56 px age column at 12 px, so the left column is three lines of which two are mostly noise once M1 is applied. The Plan AC reads literally ("Severity not recorded" text plus icon), which only A and C satisfy; the owner has to accept the UX-9 amendment explicitly. Fix: in D, drop the word and keep the "?" glyph with a `title`, or accept the stacked token knowing it is the row's least useful element.

### NIT

- n1. In D the Plan/Owner rows have no age emphasis difference from the rest, and the "?" glyph is the same symbol used for the Question lane/reason. Use a distinct "n/a" glyph (for example a dash in a circle).
- n2. B's rail dash and dot patterns read as visual noise at the left edge when scrolling (a dotted column for Low, dashes for Medium). The solid dark-red Critical rail is the only part that helps; keep that and drop the patterns, or keep them only at 8 px width.
- n3. Default selection in all phone pages is row 6, not row 1 (inherited from R1; no change needed, but the row 6 selected state is what every screenshot shows, so list-top rows are never seen in the selected state).
- n4. The desktop pane-closed table puts the title in column 3 or 4, after the severity column; at 1024 the ask is the widest column but cut at the end. Consider title first for left-to-right scanning (D wide layout does this well).

### Empty classes (stated honestly)

- No BLOCKER: no row is below 44 px, no variant fails the whole-row target, no loss of severity text (never "Low" for unknown), no horizontal overflow, no axe violation.
- No keyboard finding: the four variants behave identically (one roving tab stop; Tab from the chips lands on the selected row; `j` moves, `Enter` opens the pane, `Escape` returns focus to the row; REPRODUCED in `kb.mjs` for all four on 1440x900). Selection versus focus are distinguishable: solid blue ring plus tint for selected, dashed black ring for focused (b-states section 1).
- No contrast finding in either theme beyond what axe covers (it reports none). Severity is never colour-only: each level has a distinct glyph (triangle, double triangle, square, circle, question mark) and a word, and reasons carry a text label.

## 4. Per-variant five-second scan (390 px, 300 px downscale, today's data)

| Variant | What is it | Needs me | Urgency | Age | Verdict |
|---|---|---|---|---|---|
| A | Title is the boldest line, full width | Chip with border style + text | Severity beside the chip, 12 px | Right-aligned, faint 12 px | Clear but only 6 rows; Critical not on screen |
| B | Title bold, reason underlined | Underlined word | Severity word right, rail for Critical | Right, faint | Fastest scan (11 rows); command truncation risk; rail blank on real data |
| C | Ask headline, title grey | Icon letter + label on the meta line | Severity on the meta line | Right of the meta line | Slowest; stuck rows indistinguishable |
| D | Title bold next to chip | Chip | Severity under age, left column | Large bold 16 px, first thing seen | Best age scan; wasted "No severity" under real data |

## 5. States and zoom ladder (REPRODUCED from the states pages)

- Every reason (Approval, Question, Plan, Owner, Idle, Stuck, Error, Complete, Uncommitted, Working, Ended) is drawn unselected, selected, focused and pressed for all four variants. Offline, stale, action failed, already handled, auto-resolved, expired and skeleton rows exist; offline shows "Needs connection. Approve, Deny and Skip are off." in the tray (consistent with UX-15). Dark theme section exists and renders legibly in the interactive pages (cs-m-dark.png).
- Width ladder 160 to 1100 px: no clipped kind, severity or age, no overflow. Row height is only fixed above about 260 px; at 160 to 260 px the rows grow to 3 or 4 lines and B and D stack the severity. That matches "fixed height with line-clamp" at phone widths only; acceptable for a 200%+ zoom case. Landscape phone and real text-size scaling were not exercised (UNVERIFIED; the ladder is a proxy).
- Not drawn: a loading state for the row at a width other than 390, and the "Working" and "Ended" lanes in the interactive pages (only in the states page, as `review.md` admits).

## 6. Checking the mockups' own claims (`review.md`, `decision.md`)

| Claim | Result |
|---|---|
| Rows fully visible: A 6, B 11, C 6, D 9 at 390x844; 1440 6/11/6/8; 1024 6/10/5/8; closed 12/13/11/12 | REPRODUCED exactly (section 2). Caveat: the desktop frame is 800 px tall, not 900. |
| Axe: zero violations, both themes, all pages | REPRODUCED on 112 interactive loads and 8 states loads (my run uses default axe rules, theirs lists wcag2a/2aa/21a/21aa/22aa tags). |
| Every row >= 44 px, stretched link; no horizontal scroll | REPRODUCED (corner probe, `scrollWidth`). |
| Accessible name carries the whole row, tree is list > listitem > link | REPRODUCED. Names are 110-160 characters. |
| One roving tab stop, j/k, Enter opens, Escape returns focus | REPRODUCED for all four. |
| "Bash:" prefix needs confirming (their open issue) | Supported: `tool_name` is written to metadata (`session/review_queue_poller.go:1070`), so "Bash:" is sourced. |
| Sample AskSnippet texts are invented, marked with a dagger | True for the snippet texts, but they do not disclose the invented severities (M1) or the "(approve_plan)" and "(guidance request)" suffixes (m2). That is an omission, not a lie. |
| B truncates a title at about 25 characters, D about 22 | B reproduced (about 24). D's title also wraps/truncates only below about 320 px; on 390 px it showed full titles in the sample. |
| Recommendation A "reads the same with or without AskSnippet" | Partly justified. It excludes C, but B and D are title-led too and also read fine without a snippet. A's real advantages are the literal "Severity not recorded" text and the full title line; its cost (6 rows, 6 pane-open, M4/M5) is understated ("comfortable under thumb"). |

## 7. Recommendation

My pick: **D, with the M1 sample correction and M2/m4 fixes, as the single row anatomy for phone and for the narrow pane-open desktop list (the wide pane-closed table stays as drawn).** Reasons:
- It is the only variant that makes age (H9, the owner's triage clock) the first thing read, in 16 px bold, and it carries urgency in the same column.
- 9 rows on the phone and 8 pane-open on desktop is enough to see most of a 20-item queue in two screens (A and C: three).
- Asks get two lines, so approval commands are not middle-truncated (M2 does not apply).
- It works without AskSnippet (title-led).

Trade-offs per variant:

| Variant | Strength | Weakness | Use it when |
|---|---|---|---|
| A | Largest type; full title; literal "Severity not recorded"; safe command display | 6 rows (5-6 pane open); urgent items fall below the fold | The owner values legibility over throughput, or severity ends up present on very few rows (M1) |
| B | Densest (11/11/10); rail makes Critical obvious | 1-line ask forces middle ellipsis (M2); rail is blank on real data; underlined reason (m5); title cut at about 24 chars | Only if M2 is fixed and the owner wants 11 rows |
| C | Best when 4.2 ships and the ask is the decision | Generic headline repeated on stuck/plan/owner rows even after 4.2 (M3); tallest | Approval and question rows only (a lane-specific variant) |
| D | Age column scans fastest; 9 rows; 2-line asks | "No severity" takes a lot of the left column on real data (M1, m8); title cut at about 22 characters; reads as a table, not a card | Default pick |

Plausible hybrids:
1. **D on phone, B-style single line on the wide pane-closed desktop table.** The wide layouts are already single-line and are close to identical across variants, so nothing is lost by sharing them.
2. **A's reason chip + D's age column** (reason chip on the title line, severity inline after it, age as the left column). This keeps D's density and A's literal severity text. It needs one more render.
3. **Phone D, desktop pane-open B**: possible because the pane-open list is 579 px and fits B's full command on one line (verified at 1440: `Bash: git push --force-with-lease origin feat/queue-strip` fits), but below about 500 px (1024 pane-open, 456 px) M2 returns. Not recommended: two anatomies to maintain for one list.

Before the owner picks: re-render with the M1-corrected sample and the stated sort order (M5), then re-run the 5-row and Critical-visible checks. The H2 test (owner names the ask for two reason types in five seconds) and H9 confirmation still need the owner; I cannot do them.

## 8. UNVERIFIED

Real phone (touch, thumb reach, safe areas), screen readers (only Chrome's tree was read), forced-colors, Safari/Firefox, landscape phone, true 200% text size, and the live app with real data. Desktop rows at a true 900 px tall viewport were not rendered (the mockup frame is 800 px).

## 9. Evidence files

Screenshots (all under `/tmp/claude-1000/s/549287872060/scratchpad/r2rev/`):
- `cs-m-light.png`, `cs-m-dark.png`: four phones side by side, light and dark.
- `m-a-light.png`, `m-b-light.png`, `m-c-light.png`, `m-d-light.png` (2x), dark equivalents `m-*-dark.png`.
- `cs-s0.png`, `cs-small.png`: `?snippet=0` (today's data) and a 300 px downscale for the five-second test.
- `d-a-pane.png`, `d-b-closed.png` (pane open at 1440), `dc-a.png` to `dc-d.png` (pane closed), `d1024-*.png`, `cs-1024.png`, `cs-dclosed.png`.
- `st-b-1.png`, `st-b-3.png`, `st-b-4.png`, `st-b-5.png`, `st-b-7.png`, `st-a-3.png`, `st-a-7.png`, `st-c-4.png`, `st-d-7.png`: states-page sections (every reason x state, long text, snippet vs fallback, row-level states, width ladder).
- Scripts: `meas.mjs`, `meas2.mjs` (density), `axe.mjs`, `axe2.mjs`, `kb.mjs`, `probe.mjs`, `aria.mjs`.
