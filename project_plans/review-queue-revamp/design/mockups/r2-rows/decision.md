# R2 decision: row anatomy and information

Round: R2 (plan Story 2.3), round 2 fixes applied. Status: **awaiting owner pick**. Builds on the R1 pick (V3 desktop master-detail, V2 phone strip + tray).

Mockups (this directory; summary and measured density in `index.html`; finding-by-finding fixes in `review.md` "Round 2 fixes"; reviewer's findings in `review-ux-expert.md`):

| Variant | Phone 390x844 | Desktop V3 | States and anatomy | Hierarchy | Rows fully visible: phone / 1440 pane open / 1280 / 1024 |
|---|---|---|---|---|---|
| A | `a-mobile.html` | `a-desktop.html` | `a-states.html` | Reason chip + severity + age, title, ask (2 lines). 96 px (76 px pane open) | 6 / 9 / 8 / 7 |
| B | `b-mobile.html` | `b-desktop.html` | `b-states.html` | Title + severity token + age; chip + 1-line ask (approvals 2 lines, 78 px); reason rail. 56 px | 10 / 12 / 11 / 10 |
| C | `c-mobile.html` | `c-desktop.html` | `c-states.html` | Ask-led for approvals (and question/result rows with AskSnippet), title-led otherwise. 104 px (80 px) | 6 / 9 / 7 / 7 |
| D | `d-mobile.html` | `d-desktop.html` | `d-states.html` | Age column + short severity token; chip + title; ask (2 lines). 72 px (58 px) | 8 / 12 / 10 / 10 |
| E (new hybrid) | `e-mobile.html` | `e-desktop.html` | `e-states.html` | D's age column + literal "Severity not recorded" under it; chip leads the ask; larger type. 76 px (64 px) | 8 / 11 / 9 / 9 |

Sample data is now honest: severity only on hook-backed approvals, sorted by the app's real default (severity first; oldest-first tie-break proposed). The Critical approval is row 1 in every variant. `?sev=future` shows the invented-severity version, labelled hypothetical.

## Options

- [ ] A as drawn
- [ ] B as drawn
- [ ] C as drawn
- [ ] D as drawn
- [ ] E as drawn
- [ ] Merge: (describe)

## Recommendation (mine, not a decision; revised after round 2)

Recommend **E** for the phone and for the pane-open desktop list, with the wide pane-closed table as drawn. This **changes my earlier recommendation (A)**; the reasons come from re-measurement and the ux-expert review:

- Honest data removes severity as a differentiator: only approvals have one, so the variants that spend layout on it (B's rail, D's column) were redesigned or muted, and the cost of A's third line is no longer justified by severity.
- E keeps the plan AC's literal "Severity not recorded" text (A and C do too; B and D need the UX-9 short-token amendment), puts age (the H9 triage clock) first at 16 px bold, shows the full title on its own line, and leads the ask with the reason chip. It fits 8 rows on 390x844 (UX-2 needs 5) and 9 to 11 beside the pane.
- A remains the conservative alternative (6 phone rows, 7 to 9 pane open; largest type). D is the density fallback (8 phone rows, 10 to 12 pane open) if the owner accepts the short token. B is only worth it for 10 phone rows if the owner accepts 78 px approval rows; C is not recommended for phone (two layouts in one list, 6 rows).
- Caveats: E is my own hybrid and has not been through an independent review pass; its chip indent uses per-reason widths measured in Chrome (`gen/chipw.mjs`), which can drift with fonts. A re-review of E before R3 is cheap and advisable.

## Inputs the owner should know

- Severity exists only on hook-backed approvals today (`session/review_queue_poller.go:1079`, `ReviewQueuePanel.tsx:1144-1146`). Showing urgency on stuck, error, idle or complete rows would be new backend work.
- Sort today is severity first with Not recorded ranked with High (`ReviewQueuePanel.tsx:172-177,596`, `riskLevel.ts:8-16`); the oldest-first tie-break and the "needs you" tier split in the samples are proposed. Side effect: a Medium approval sorts below every Not-recorded row; consider approvals-before-stale as a tie-break.
- Every non-approval ask is invented sample text marked with a dagger ("needs AskSnippet (Story 4.2)"); `?snippet=0` shows what ships without it. Stale rows use the real `FormatDuration` text ("31m 12s").
- Age is time in queue (`detected_at`), per H9. Path, program, branch, tags and repo are not on any row (UX-10).
- At a true 1440 px viewport the list beside the pane is 726 px (not 579 px); compact one-line-ask rows are used whenever the pane is open, the wide table only when it is closed.
- Rows are buttons now; Story 4.6 should settle `aria-current` vs `aria-pressed` vs listbox `option`.

Owner pick: PROVISIONAL E (row anatomy: D's age column with A's literal reason/severity text), by stop rule on 2026-12-17 under the owner's /goal "ship it, merge all PRs". Marked "provisional, default by stop rule"; the owner can override at any time, and the dense layout stays behind `review_queue_dense_layout` (default off) so no user-visible risk. E has had no independent review beyond the builder's checks; A is the fallback.

Changes demanded for R3: PENDING

Hypothesis outcomes (confirm / refute): H2 PENDING, H9 PENDING
