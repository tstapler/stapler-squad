# R3 decision: detail view, default tab, mobile navigation

Round: R3 (plan Story 2.4). Status: **awaiting owner pick**. Builds on the R1 pick (V3 desktop master-detail, V2 phone strip + bottom tray) and the provisional R2 pick (row E; rows here are a simplified E).

Open `index.html` first. Every page is rendered by one script (`r3.js`); the "Mockup controls" button on each variant page sets terminal latency, outcome, network state, history mode and data-source tags.

## Variants

| Variant | Desktop (1440x900, 1024x768; modal at 960 px and below) | Phone 390x844 | What it is |
|---|---|---|---|
| D1 ask first | `d1-desktop.html` | `d1-mobile.html` | Full ask panel and actions; terminal loads only after "Open terminal" (key `t`). No stream is opened for items decided from the ask. |
| D2 terminal first | `d2-desktop.html` | `d2-mobile.html` | Terminal fills the pane (snapshot-first paint when the flag is on); ask is a docked 2-line clamp with "Show full ask" and the actions. |
| D3 split | `d3-desktop.html` | `d3-mobile.html` | Ask panel on top, terminal below, both visible. Phone: full ask above a compact terminal strip. |

Other pages: `states-a.html` (All clear, offline, stale 2 m, stale 5 m, new items, resolved elsewhere, skip with undo; each has a desktop and a phone frame), `states-b.html` (terminal connecting, snapshot, ready, failed, ended for all three variants on desktop and phone, answer sheet, plan review, armed Critical, stuck and idle items), `mobile-reach.html` (three Prev/Next placements with the bottom-third band).

## Hypotheses (outcome is the owner's; mockup evidence only)

- H3 (ask-first preferred when the ask is complete): PENDING. The ask is complete for hook-backed approvals only; for questions, plans and every non-approval reason it needs data that does not exist on `ReviewItem` today (tags `questionkit`, `plan`, `needs 4.2` in the pages; table in `index.html`).
- H4 (bottom third reach): all three placements put Approve's centre in the bottom third and above the 64 px nav (measured, below). Mis-tap risk is not measurable in a static mockup: PENDING owner on a real phone.
- H5 (swipe as accelerator): drawn as step-only (never approve, deny or skip); Prev/Next buttons are the single-pointer alternative. PENDING owner.
- H8 (one status slot): offline, stale and new use the same slot; two simultaneous conditions are not drawn. PENDING.

## Measured (Chrome, `gen/kb.mjs`, `gen/measure.mjs`)

| Mobile placement of Prev/Next | Approve top-bottom (y in 844) | Tray height | Bottom third starts at y = 563 | Above nav top (y = 778) |
|---|---|---|---|---|
| Stepper row above the actions (default) | 728-772 | 107 px | yes | yes |
| Flank: Prev, actions, Next in one row; Skip below | 678-722 | 107 px | yes | yes |
| Header: Prev/Next beside the title; tray has actions only | 728-772 | 57 px | yes | yes |

Bottom chrome on the detail screen is tray plus 64 px nav: 171 px (stepper, flank) or 121 px (header). R1's list tray was 79 px plus nav (143 px). The header placement keeps the detail header at 56 px (Prev/Next share it) and saves 50 px of tray, which goes to the ask.

Desktop: actions fully visible without scrolling at 1440x900 and 1024x768 for approval, question, plan and stuck items in all three variants. Terminal height left: D1 200 px (fixed, once opened), D2 346 to 510 px, D3 156 to 492 px (the 156 px case is the question item at 1024x768, where the ask panel scrolls by 1 px).

## Terminal cost (from `implementation/findings-1.3-baseline.md`; flags `terminal_ws_pool` + `ghostty_renderer` on)

| Case | Desktop p50 / p95 | Mobile p50 / p95 |
|---|---|---|
| First select of a session after page load | 417 / 1177 ms | 331 / 1264 ms |
| Cold revisit (hub torn down) | 127 / 183 ms | 148 / 165 ms |
| Re-select of the session just left (pool entry warm) | 62 / 118 ms | 48 / 48 ms |
| Flags off, cold | 418 / 484 ms | 388 / 424 ms |

Triage visits each item once, so most selects are first selects. The ask panel paints from row data with no network wait in every variant (the engine renders it synchronously; the terminal region shows its state inside the frame), so none of D1 to D3 blocks the decision on the terminal. What differs is the terminal work per item.

- **What D1 saves.** In the 8-item sample queue, 6 items are decided from the ask (3 approvals, 2 questions, 1 plan). D1 attaches 0 terminals for them; D2 and D3 attach 6. At the first-select p50 that is 6 x 417 = about 2.5 s of terminal work on desktop and 6 x 331 = about 2.0 s on mobile, at p95 each one can take over 1.1 s. This is arithmetic on the baseline, not a measured end-to-end triage run, and it is stream and data cost, not decision latency. On a phone over Tailscale the connect legs grow (baseline limitation), which favours D1.
- **What D1 costs.** An operator who wants the terminal pays one extra action (tap, or `t`) and then waits the full first-select cost in view (417 ms p50 desktop, 331 ms p50 mobile, p95 over 1.1 s), where D2 and D3 overlap that load with reading the ask. If the operator wants the terminal for most items, D1 is slower than D3 by roughly that load time per item. The extra tap itself is not measured.
- **Where the ask is only a label** (stuck, error, idle, complete, uncommitted: `ReviewItem.context` is a pattern label until Story 4.2), the terminal is the evidence, so D1 alone makes these items worse than D2 or D3.

## Recommendation (mine, not a decision)

`DefaultTab` is resolved per surface and reason, not one global value:

| Surface | Reason | DefaultTab |
|---|---|---|
| Phone (and the desktop modal at 960 px and below) | approval (hook-backed), question, plan review, owner action | `summary` (D1) |
| Phone | stuck, error, idle, complete, uncommitted | `terminal` (D2 style) until AskSnippet ships; after it, `summary` for idle and complete, `terminal` for stuck and error |
| Desktop wide pane (above 960 px) | all | `split` (D3) |

Reasons: on a phone the bottom tray owns the decision and the terminal is the expensive, bandwidth-heavy part, so ask-first with the terminal on demand fits the glance job; on a desktop pane there is room for both and the terminal arrives while the operator reads, so D3 costs no waiting. A "dwell" mount (start the terminal only after the item has been selected for about 300 ms, so rapid j/k does not open a stream per row) is a candidate for D3; it is not drawn or measured here.

Step navigation: use history `replace` for stepping and for desktop pane selection, and a single `push` when detail opens from the list on phone or modal. Evidence (`gen/kb.mjs`, Chrome): after open plus 2 steps, `push` leaves history depth 3 and one Back goes to the previous item; `replace` leaves depth 1 and one Back returns to the list (UX-26). Trade-off: with `replace` the browser Back never retraces the item sequence; Previous and `[` do that. Story 4.8 stays optional polish per requirements.md.

Prev/Next on phone: stepper row above the actions (default drawn). It gives the 44 px targets the most room and keeps Deny and Approve apart; the header placement is the fallback if 171 px of bottom chrome is too much. Primary action is on the right (right-hand reach); a left-handed mirror is not drawn.

Stale rule (proposed, UX gap assigned to R3): stale after 60 s without an update; writes stay enabled up to 4 minutes (a hook-backed approval times out at 4 minutes per the baseline findings), disabled beyond with "Needs fresh data". The 60 s and 4 min figures are not tested against real poll cadence.

"Resolved elsewhere" uses a **Show** button, not **Undo** as the plan text says: another window made the decision, so nothing can be undone from here, and UX-13 forbids promising a reversal that cannot happen. Show opens the item read only.

## Options

- [ ] D1 everywhere
- [ ] D2 everywhere
- [ ] D3 everywhere (phone gets the compact terminal strip)
- [ ] Per-surface and per-reason table above (recommended)
- [ ] Other: (describe)

Step navigation: [ ] `replace` (recommended)  [ ] `push`
Prev/Next on phone: [ ] stepper (recommended)  [ ] flank  [ ] header

Owner pick: PROVISIONAL, the recommendation below (DefaultTab: summary/ask panel on phone and desktop modal for approval, question, plan and owner-action items; terminal for stuck/error/idle/complete/uncommitted on phone until AskSnippet (Story 4.2) ships; split (D3) in the wide desktop pane; step navigation uses history replace with one push when opening detail from the list; "Resolved elsewhere" offers Show, not Undo). Recorded 2026-12-17 by stop rule under the owner's /goal "ship it, merge all PRs". Marked "provisional, default by stop rule"; the owner can override at any time and the layout stays behind `review_queue_dense_layout` (default off).

Changes demanded for R4: PENDING

Hypothesis outcomes (confirm / refute): H3 PENDING, H4 PENDING, H5 PENDING, H8 PENDING

## Open issues and unverified items

- Leaving a focused terminal by keyboard: Escape must reach the agent (interrupt), so the mockup uses F6 and a visible "Leave terminal" button. Whether Tab, F6 or another chord is free in the real terminal component is UNVERIFIED; R4 decides.
- Question options inline in the ask panel assume the question text and options can be read at selection time (questionkit or AskSnippet); not verified in code.
- Plan and owner-action in-place approval depends on `getAvailableActions`; the mockup draws the "Open in backlog only" case.
- Rows are a simplified R2 E (short "No severity" token with the full text in the accessible name; 68 px); R2 E itself had no independent review.
- Not tested on a real device or with a real screen reader; touch swipe was checked with synthetic pointer events only.
