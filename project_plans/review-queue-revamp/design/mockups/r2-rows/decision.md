# R2 decision: row anatomy and information

Round: R2 (plan Story 2.3). Status: **awaiting owner pick**. Builds on the R1 pick (V3 desktop master-detail, V2 phone strip + tray).

Mockups (all in this directory; summary and measured density in `index.html`):

| Variant | Phone 390x844 | Desktop V3 | States and anatomy | Hierarchy | Rows fully visible phone / 1440 / 1024 |
|---|---|---|---|---|---|
| A | `a-mobile.html` | `a-desktop.html` | `a-states.html` | Reason chip + severity + age, then title, then ask (2 lines). 96 px | 6 / 6 / 6 |
| B | `b-mobile.html` | `b-desktop.html` | `b-states.html` | Title + severity + age, then reason word + 1-line ask; severity rail. 56 px | 11 / 11 / 10 |
| C | `c-mobile.html` | `c-desktop.html` | `c-states.html` | Ask is the headline (2 lines), title muted, meta line with reason icon + label, severity, age. 104 px | 6 / 6 / 5 |
| D | `d-mobile.html` | `d-desktop.html` | `d-states.html` | Age-first column (age over severity), reason chip + title, then ask (2 lines). 72 px | 9 / 8 / 8 |

Review: see `review.md` (self-review; ux-expert pass 2.3b pending). Hypotheses under test: H2, H9 (design/ux.md section 4).

## Options

- [ ] A as drawn
- [ ] B as drawn
- [ ] C as drawn
- [ ] D as drawn
- [ ] Merge: (describe, for example C on desktop, A on phone; or B's rail on A)

## Recommendation (mine, not a decision)

Recommend **A** for both phone and desktop, because:
- It reads the same with or without AskSnippet (Story 4.2, not built): the ask is the third line, so a generic detector label costs little, whereas C's headline would be a pattern label ("Waiting for explicit user input") on most non-approval rows until 4.2 lands (C has a title-led fallback, but then it is A-like with a different order).
- It shows the literal "Severity not recorded" with an icon (plan AC), and the whole title on its own line.
- 6 rows fit on the phone (UX-2 needs 5) with 96 px rows that stay comfortable under thumb.

Trade-offs: B (11 rows) and D (9 rows) triage faster by scanning but truncate titles harder and use the short "No severity" token; C is best for a decision-from-the-row read if 4.2 ships and is the closest to H2, but is the tallest (5 rows at 1024x768). If the owner prefers density, B is the strongest; if the owner expects 4.2 to ship, C.

## Inputs the owner should know

- Every non-approval ask line in the mockups is invented sample text marked with a dagger; `?snippet=0` shows what ships without Story 4.2.
- Age is time in queue (`detected_at`), per H9.
- Path, program, branch, tags and repo are not on any row (UX-10).
- Wide list (>= 700 px) uses a single-line layout per variant; with the pane open the desktop list is phone-width and uses the phone layout.

Owner pick: PENDING

Changes demanded for R3: PENDING

Hypothesis outcomes (confirm / refute): H2 PENDING, H9 PENDING
