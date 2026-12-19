# Requirements: review-queue-revamp

**Date**: 2026-12-16
**Type**: feature addition (UX redesign + performance of an existing page)
**Complexity**: 3 — system design (multiple epics: terminal-load latency, information density on desktop and mobile, iterative design reviews with mockups; cross-cuts the terminal streaming path)

## Problem Statement
The operator triages the Review Queue (`web-app/src/app/review-queue/page.tsx`, `components/sessions/ReviewQueuePanel.tsx`) by clicking through queued sessions to see what each agent needs. Two things slow that loop:
1. **Terminal load latency.** Each selected session's terminal takes noticeably long to become usable, so stepping through N items costs N waits.
2. **Wasted vertical space and low information density**, especially on mobile: the header/chrome above the queue pushes the actionable content down, and the queue rows/detail don't surface the facts needed to decide (why it is in the queue, what it is asking, severity, age) without opening the terminal.

## Baseline
(Current behavior, to be measured in Phase 2 — not yet quantified.)
- Click a queue item -> `SessionDetail` opens with the terminal tab selected by default; terminal connects on demand.
- Page header and panel chrome consume a large share of the mobile viewport before the first queue row.
- Existing related work: `project_plans/review-queue-jump-fix`, `review-queue-severity`, `review-queue-event-driven`, `review-queue-onboarding-modal`, `review-queue-input-required-fix`.

## Users / Consumers
The single owner/operator triaging agent sessions on desktop and (frequently) phone; keyboard-driven on desktop, touch on mobile.

## Success Metrics
- Click (or j/k advance) to first usable terminal paint: baseline measured in Phase 2; target materially lower (proposed: p50 < 300 ms for the next item in queue via prefetch/warm pool, p95 < 1 s). Exact numbers set after measurement.
- Mobile: first queue row and the primary action visible above the fold with the header/chrome reduced (proposed: chrome <= ~25% of a 390x844 viewport; baseline measured).
- Rows show decision-critical info (reason/severity/age/ask summary) so a typical item can be triaged without opening the terminal.
- No regression to existing review-queue behaviors (auto-advance, focus, owner-action, keyboard shortcuts, tests under `app/review-queue/__tests__`).

## Size
Large (3–15M CU), informational. Full scope is the default.

**Wall-clock blockers**: owner picks among mockup variants at each design-review round (owner decision); a manual phone check of the final layout (device run); live-instance rollout flag flip after soak (owner).

## Constraints
- Must work on mobile and desktop (owner standing requirement): touch targets, responsive layout, mobile keyboard behavior.
- Web app is Bun-based; routing through `@/lib/nav`; styles via vanilla-extract; new page rows need `route-meta.ts` (no new page expected).
- Rollout flags must be live-settable through the feature-flag service, not env vars.
- Do not touch the live `:8543` instance for testing; use the manual-instance recipe.

## Non-functional Requirements
- **Performance SLO**: terminal-ready latency per above; prefetching must not exceed a bounded number of concurrent terminal streams (resource/WS-pool limits, `terminal_ws_pool`).
- **Scalability**: queues of tens of items; warm set bounded regardless of queue size.
- **Security classification**: internal; no new data exposure.
- **Data residency**: no special requirements.

## Scope
### In Scope
- Measure and reduce time-to-usable terminal when moving between queue items (e.g., warm/prefetch next items, lazy default tab, skeleton/last-snapshot instant paint — options to be researched, not pre-decided).
- Iterative design review rounds with HTML mockups (desktop + mobile) for a denser queue page: header/chrome compaction, row information design, detail layout. Each round: mockup -> UX review -> owner feedback -> revise.
- Implement the chosen design behind a flag; update tests and docs/registry as needed.

### Scope notes (plan repair iteration 2)
- **Conditional backend work is in scope**: a server-side streaming-hub warm-hold (plan Story 3.7) and an additive `ask_snippet` proto field on `ReviewItem` (plan Story 4.2) may be built if measurement or the audit triggers them. Neither is a review-gate, detection, membership or severity change, so the Out of Scope items below still hold.
- **Desktop compaction means strip and rows only**: the shared `Header` is unchanged on desktop (>= 900 px); header compaction is mobile-only (below the 900 px header-hide breakpoint). This keeps the shared-Header rabbit hole closed.
- **Three flags, not two**: `review_queue_dense_layout`, `review_queue_prefetch` and `review_queue_snapshot_first`. Layout and prefetch are separate as required; snapshot-first is a third so the paint change can ship and roll back alone, and prefetch is inert unless snapshot-first is on.
- Story 4.8 (history `replace` for step navigation) is optional polish and not required for the success metrics.

### Out of Scope
- Changing queue membership/severity/detection logic.
- Backend review-gate or notification changes.
- Redesigning the session terminal component itself beyond load-path changes.

## Rabbit Holes
- Prefetching terminals multiplies WS streams / server pane captures; needs a cap and eviction.
- ghostty-web WASM init vs. stream connect: which dominates load time is unknown until profiled.
- Mobile browser chrome/keyboard viewport units (dvh/visualViewport) interplay with a compact header.
- Header is shared across pages (`components/layout/Header.tsx`); compaction must not regress other routes.

## Alternatives Considered
- Warm pool of terminals for next-N queue items vs. snapshot-first paint (static last frame, then attach live) vs. server-side pre-rendered scrollback payload.
- Collapsing header on scroll vs. a dedicated compact queue-mode header vs. moving controls into a bottom bar/tray.
- Master-detail split (desktop) vs. swipe-through card stack (mobile).

## Feasibility Risks
- Terminal latency may be dominated by server-side tmux capture/control-mode attach, not client work.
- Dense rows risk hurting touch-target size and readability on mobile.

## Observability Requirements
Client timing metric for select-to-terminal-ready (and warm-hit vs cold), reusing the client telemetry beacon (`docs/reference/client-network-telemetry.md`, `docs/reference/terminal-latency-telemetry.md`); a dashboard panel to compare before/after.

## Risk Control
Live-settable feature flag for the new layout and for prefetch separately; old layout remains until owner flips default; rollback = flip flag off.

## Open Questions
- Where does the time go (WASM init, WS connect, capture, first paint)?
- How many terminals can be safely kept warm?
- Which row fields best predict "can triage without opening the terminal"?
- Should the default tab for queue items be something lighter than the terminal (summary/ask)?

### Unresolved after Phase 2 research
- *(unresolved after Phase 2 research)* Where cold-select time goes: click-to-mount is unmeasured, and cold-hub cost (hub start, restore check, forced redraw, pane capture) has no sample. Plan resolves it by shipping the click-anchored warm/cold select-to-ready metric first.
- *(unresolved after Phase 2 research)* Live defaults of `terminal_ws_pool` and `ghostty_renderer`; whether the ghostty path shares the xterm-typed pool; whether the Go detector puts an ask snippet in `ReviewItem.context`.
