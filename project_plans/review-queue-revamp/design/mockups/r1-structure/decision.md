# R1 decision: structure and chrome

Round: R1 (plan Story 2.2). Status: **awaiting owner pick**.

Mockups (open at the stated viewport; each `*-mobile.html` measures its own top chrome at load):

| Variant | Desktop | Mobile 390x844 | Summary |
|---|---|---|---|
| V1 | `v1-desktop.html` | `v1-mobile.html` | Single sticky QueueStrip (52 px) + LaneChip row (44 px); focused row expands in place with actions; detail is a modal. Top chrome measured 96 px (11.4% of 844). |
| V2 | `v2-desktop.html` | `v2-mobile.html` | Strip only (52 px, lanes behind an "All 20" picker) + bottom action tray above BottomNav (64 px). Top chrome 52 px (6.2%). |
| V3 | `v3-desktop.html` | `v3-mobile.html` | Desktop master-detail (list stays visible, ask panel + terminal in a right pane); phone degrades to a list (no tray, BottomNav only) -> full-screen detail with its own 56 px tray. |

Review: see `review.md` (ux-expert findings). Hypotheses under test: H1, H6, H7, H8 (design/ux.md section 4).

Non-response checkpoint (plan Epic 2 stop rule): 3 calendar days from presentation. If no reply, the provisional pick is V1, marked "provisional, default by stop rule".

## Options

- [ ] V1 as drawn
- [ ] V2 as drawn
- [ ] V3 (desktop) with V1 or V2 behaviour on phone (state which)
- [ ] Merge: (describe, for example V1 strip + V2 tray)

Owner pick: PENDING

Rationale: PENDING

Changes demanded for R2: PENDING

Hypothesis outcomes (confirm / refute): H1 PENDING, H6 PENDING, H7 PENDING, H8 PENDING

## Inputs the owner should know

- `design/measurements.md` section 3: the shared `Header` is not mounted at any width in the current app shell, so "desktop keeps the shared Header" (ADR-041 decision 2) needs amending before Story 4.4; the 56/64 px `--header-height` subtraction is real on every width.
- `design/measurements.md` section 2: Story 4.2 (ask snippet proto + server) is TRIGGERED; rows for non-approval reasons show a placeholder tagged "needs AskSnippet (Story 4.2)".
- The real-browser chrome budget (Story 2.1 Task 2.1a) is not measured on the live app; the mockup measurements are of the static HTML only.
