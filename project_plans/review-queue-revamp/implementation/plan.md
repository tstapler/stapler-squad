# Implementation Plan: review-queue-revamp

**Feature**: Faster, denser Review Queue: select-to-terminal-ready latency cut via snapshot-first paint, lazy default tab and flag-gated prefetch; a compact, information-dense queue layout (desktop and 390x844 mobile) chosen through iterative mockup review rounds.
**Date**: 2026-12-16
**Status**: Ready for implementation (repair iterations 1 and 2 applied; re-review pending)
**ADRs**: [ADR-040](../decisions/ADR-040-flag-split-and-bounded-prefetch-warm-set.md), [ADR-041](../decisions/ADR-041-queue-mode-compact-header-and-row-seam.md)

Paths are relative to the repo root; web-app source paths are written in full (`web-app/src/...`). Research inputs: `../requirements.md`, `../research/{stack,features,architecture,pitfalls,ux,build-vs-buy}.md`.

---

## Step 0.5: Alternatives explored (CREATIVE pass)

| Approach | Key strength | Key weakness |
|---|---|---|
| **A. Measure-first, client-only, flag-gated layers** (metric -> snapshot-first + lazy tab -> bounded prefetch -> dense layout from mockups; server prewarm only if data demands) | Every step is gated by evidence and its own live flag; no backend change; legacy path stays byte-identical when flags are off | Cold-hub server cost (the likeliest large term, architecture.md section 2) is addressed only indirectly until the metric says otherwise |
| **B. Server-first prewarm** (hold hubs for queue head when an item enters the queue, precompute first-paint frame) | Hides cold hub + capture for every client, including phones on slow links | Adds a "warm hold" concept to hub lifecycle (5 s teardown grace) with no measurement yet proving cold hub dominates; backend change in the streaming hot path |
| **C. Master-detail rebuild** (inline split pane on desktop, remove modal, keep terminals mounted) | Instant switching on desktop by construction | Re-engineers the modal/focus-trap/auto-advance boundary the jump-fix tests pin; WebGL-context and remount risk (architecture.md option C); touches the 1961-line panel heavily |

**Chosen: A**, with B held as a conditional Story (3.7) triggered by E1 data, and C's master-detail kept as a mockup option the owner may pick in E2 (it would then reuse the seams built in E4, not a rewrite).

---

## Domain Glossary

| Term | Definition | Notes |
|---|---|---|
| `SelectToReady` | Recorder/type name (`selectToReady.ts`). Client metric: ms from the user's selection event (click, j/k, next/prev, auto-advance) to first correct paint of that session's terminal | New; anchored at selection, not at TerminalOutput mount (existing `ttfp_*` starts at mount) |
| `SelectionOrigin` | Union `"click" \| "keyboard" \| "step" \| "auto_advance" \| "deep_link"` | Console-line field of a `SelectToReady` sample, not a metric label; bounded cardinality |
| `WarmClass` | Union `"warm_hit" \| "snapshot_then_live" \| "cold"` | Encoded as the beacon stage `select_ready_warm` / `select_ready_snapshot` / `select_ready_cold` (Story 1.1s). **Naming rule for this plan**: wire/metric names are the `select_ready_*` stages; `SelectToReady` is only the recorder/type name; a "sample" is one `select_ready_*` beacon. `warm_hit` = the docked pool entry was created by `prewarm()` (a `PrewarmedEntry` consumed); `snapshot_then_live` = pool entry from an earlier visit, or a snapshot placeholder; `cold` = neither. The live stream always attaches at mount in every class (ADR-040 decision 2) |
| `WarmSet` | The bounded, ordered set of session ids the prefetcher keeps warm (current-next 1-2, optionally prev 1) | Owned by exactly one module (`useReviewQueuePrefetch` + `TerminalPool.prewarm`); never computed by callers |
| `PrewarmedEntry` | A `TerminalPool` entry created by `prewarm()` and populated with one snapshot frame, not yet docked and with NO stream; protected from LRU eviction while its id is in the `WarmSet` | Distinct from pinned/docked entries. Stale and read-only until live attach, as a property of the entry enforced in `TerminalPool`/`warmPolicy.ts` independent of any flag. Owner: `TerminalPool` (Terminal only). No module owns a prefetched stream: none exists |
| `WarmTarget` | The session id(s) the prefetcher chooses, computed after selection and auto-advance have settled | Derived from `reviewQueueItems` snapshot order, the same order j/k traverses |
| `StaleFrame` | Any snapshot-painted Terminal shown before the live stream attaches: a snapshot-first placeholder or a `PrewarmedEntry` | Visibly marked and read-only; never accepts input until live attach. Enforced per entry in `TerminalPool`, not per flag |
| `QueueDensityMode` | Union `"legacy" \| "dense"` derived from flag `review_queue_dense_layout` | Sum type; exhaustive switch at the panel seam |
| `QueueModeFrame` | Route-scoped compact chrome: wrapper-scoped `--header-height: 0px` at all widths, because no Header is mounted (ADR-041 amended) | Does not edit `components/layout/Header.tsx`. Replaces the earlier name `QueueModeHeader` |
| `QueueStrip` | Single sticky ~48-56 px strip merging title, count, oldest age, filter chip and overflow menu | Replaces title row + stats + banners + filter row in dense mode |
| `LaneChip` | Collapsed summary chip for Pending Questions / Plan Reviews / Currently Working | Replaces three stacked inline cards in dense mode |
| `QueueRow` | The dense row component (`ReviewQueueRow`): state glyph + title + one-line ask + age; whole row is one >= 44 px target | One component for mobile and desktop (CSS variants), not two forks |
| `AskPanel` | The ask/summary panel in the queue detail (command, question + options, last message, PR state, Approve/Deny/Answer/Skip) | Paints from row data with no network wait; independent of `DefaultTab` (Story 4.9) |
| `AskSnippet` | One-line text describing what the agent is asking (command, question, last agent message) | Source: existing `context`/metadata; new field only if Story 4.2 is triggered |
| `DefaultTab` | The `SessionDetailTab` the queue opens (`terminal` today; `summary`/ask panel if chosen) | Decision from design round R3 |
| `DesignRound` | One cycle: mockup -> ux-expert review -> owner pick | Owner pick is a named wall-clock blocker |
| `ReviewItem` | Existing proto message for a queue entry (`proto/session/v1/types.proto`) | Not changed unless Story 4.2 triggers |

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|---|---|---|---|---|
| Prefetch policy (`useReviewQueuePrefetch`) | Strategy over an existing pool + single owner of the cap | GoF / pitfalls A1 | Callers warming ad hoc | Bounded-set invariant must live in one place |
| `TerminalPool.prewarm` | Extend existing LRU with a "prewarmed" protection class (Terminal + one snapshot frame only, no stream) | Keyed cache with pinning | New LRU lib; from-scratch pool | build-vs-buy.md: pool already has pin/dock/LRU semantics and tests |
| Layout switch (legacy vs dense) | Branch by Abstraction at the panel seam, `QueueDensityMode` sum type | Fowler | Editing `ReviewQueuePanel.tsx` in place | File is 1961 lines, already past limits; legacy path must stay exact |
| Compact header | Route-scoped `--header-height: 0px` wrapper override at all widths (no Header is mounted) | ADR-041 | Collapse-on-scroll global header; editing `Header.tsx` | Shared header regressions (pitfalls B2); layout-shift/RO storms (A5) |
| Row | Presentational component with `recipe()` variants | vanilla-extract / css-architecture.md | Separate mobile and desktop rows | jscpd 0.14% gate; one component with CSS |
| `WarmClass`, `SelectionOrigin`, `QueueDensityMode` | Sum types (string-literal unions + exhaustive `never` check) | type-driven-design | Booleans (`isWarm`) / free strings | Metric labels must be bounded and exhaustively handled |
| Session id in metrics | Never a label | client-network-telemetry.md | Per-session label | Cardinality (pitfalls A7) |
| Stale snapshot paint | State machine `snapshot -> live` with read-only guard held by every pool entry painted from a snapshot (`PrewarmedEntry` or placeholder) in `TerminalPool`, independent of flags | type-driven-design | Guard gated by `review_queue_snapshot_first` only; input allowed over stale frame | Keystrokes into a misread screen (pitfalls A6); prefetch-on with snapshot_first-off would otherwise expose it |
| Swipe triage | Deferred; if adopted, library in lazy chunk | build-vs-buy.md | Bespoke swipe; reuse `gestureMachine.ts` | Known bug source; initial-JS gate <= 1 KB |
| Virtualization | Not added (queue is tens of items); `content-visibility: auto` if needed | build-vs-buy.md | New virtualization lib | Zero bundle growth |
| Flags | Three independent live-settable flags (`review_queue_dense_layout`, `review_queue_prefetch`, `review_queue_snapshot_first`) via feature-flag service, parsed once by `resolveReviewQueueFlags`. Rationale for three (not two): requirements demand layout and prefetch separately; snapshot-first is a third because it changes what is painted, can ship and roll back alone, and prefetch depends on it (`prefetchCap` is forced 0 unless `snapshotFirst` is on) | repo rule / ADR-040 | Env vars; one combined flag; a fourth flag for the lazy tab | Latency steps individually reversible |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|---|---|---|---|
| `web-app/src/components/sessions/ReviewQueuePanel.tsx` (1961 lines, ~60 hooks, low churn) | God component, past size limits | **Isolate via seam** (Story 4.3: `ReviewQueueRow`, `QueueStrip`, `LaneChip` as new files; panel only chooses by `QueueDensityMode`) | Low churn + flag rollout make a pre-refactor poor value; extending in place worsens the violation |
| `web-app/src/app/review-queue/page.tsx` (493 lines; selection, modal, auto-advance) | Remount via `key={selectedSession.id}`; every step `router.push`; refs-as-closure pattern | **Extend as-is** with small hooks (`useReviewQueuePrefetch`, select timing); net growth budget <= 60 lines (Story 4.3 AC) | Covered by `app/review-queue/__tests__`; additions are small and hook-shaped |
| `web-app/src/components/sessions/TerminalOutput.tsx` (2534) and `web-app/src/lib/terminal/TerminalPool.tsx` (799) | Large; deliberate gap: Terminal cached across selections, stream is not | **Extend as-is, narrowly** (warm label, snapshot-first loading state via `warmRef`, `prewarm()`); no restructuring. **Bounds**: `TerminalOutput.tsx` net growth <= 80 lines in total across 1.1c, 3.1c, 3.2b, with no new `useEffect` in the file (logic goes in `useSelectTiming.ts`, `StaleFrameOverlay`, `warmPolicy.ts`); `TerminalPool.tsx` net growth <= 120 lines with policy in `warmPolicy.ts`; these stories edit one file so they run in one worktree in this order: 1.1c, 3.1c, then 3.2b only if on-demand connect needs the file (else it stays in `SessionDetail`) | Redesign of terminal is out of scope; additions are bounded |
| `web-app/src/components/layout/Header.tsx` | Shared across routes; many `var(--header-height)` consumers | **Isolate via seam** (queue-mode variant by route, ADR-041) | A shared edit shifts every page |
| `SessionDetailView.tsx` detail header (two header bands, small icon buttons) | Dense chrome on mobile | **Isolate via seam**: compact detail-header variant selected by prop from the queue only | Component also serves non-queue pages |

---

## Migration Plan

Omitted unless Story 4.2 triggers (proto field on `ReviewItem` is additive; no DB migration; proto regenerated via `make proto-gen`, `gen/` is gitignored). No other schema or data changes.

## Observability Plan

- **Logs**: client `console` debug only; no new server log lines unless Story 3.7 triggers (then structured `prewarm` start/stop with session-key hash, not raw id in metric labels).
- **Metrics** (reuse the client telemetry beacon, `docs/reference/client-network-telemetry.md`; labels bounded, no session ids):
  - **Encoding (decided, Story 1.1s)**: the browser beacon carries only a fixed stage name, a duration and the existing `backend`/`listener` enums (`docs/reference/terminal-latency-telemetry.md:14,35-37`; unknown stages become `unknown` via `NormalizeStage`, `internal/termlat/termlat.go:81`; client stages are whitelisted in `server/analytics/client_metrics.go` `clientTermStages`). A fixed stage-enum encoding is chosen over new label dimensions because it adds no label cardinality and touches only two Go enums. New client stages (7, all browser-side): `select_ready_cold`, `select_ready_snapshot` (`snapshot_then_live`), `select_ready_warm` (`warm_hit`) for the total, and `select_to_mount`, `mount_to_connect` (reuses semantics of `ttfp_connect`), `connect_to_first_data`, `first_data_to_paint` for the cold split. `origin`, `renderer`, `ws_pool` and `viewport` are NOT metric labels: `origin` and the others are recorded in the client console debug line and in the Story 1.3/5.5 harness output only; `viewport`/`ws_pool` are fixed per harness run, so each run is a separate baseline file. If a later need for `origin` on a dashboard arises, add one bounded `origin` enum to `termlat.Labels` as its own change.
  - `warm_set_size` and `prewarm_outcome` (`used|evicted|cancelled|failed|skipped_hidden|skipped_pool_pressure`) are client console/debug counters only (exposed on a `window.__ssqQueueDebug` read hook for the harness), not Prometheus series; the dashboard (5.4) shows only the stage series above.
  - Existing `review_queue_item_opened` gains `layout` only if it already goes through a bounded-label path (verify in 1.1s; otherwise console-only).
- **Dashboard**: add a before/after row to the `ssq-terminal-experience` dashboard (`docs/how-to/find-terminal-input-lag.md`): `select_ready_cold|snapshot|warm` p50/p95 per stage and the four split stages (`select_to_mount`, `mount_to_connect`, `connect_to_first_data`, `first_data_to_paint`); before/after for the layout flag comes from the committed harness output files, not a label or gauge.
- **Alerts**: no new alerts. Existing echo p95 alert is the regression guard for prefetch side effects (forced-redraw resize on other viewers).

## Risk Control

- **Feature flags** (both live-settable via the feature-flag service / Settings -> Features; registered in `server/services/flagsvc/feature_flag_specs.go`; web-read via `useFeatureFlagValue`; never env vars):
  - `review_queue_dense_layout` default **off** (new layout; legacy path exact).
  - `review_queue_prefetch` default **off** (Terminal-only warm set; off path is the exact current behavior).
  - `review_queue_snapshot_first` default **off** (snapshot-first paint and the `snapshot_then_live`/`warm_hit` classification; keeps latency steps individually reversible, ADR-040).
  - **Superseded (ADR-042):** `prefetchCap` now depends on `review_queue_prefetch` and `terminal_ws_pool` only; `review_queue_snapshot_first` is a no-op. The rule below is the original design.
  - **Flag interaction rule**: `resolveReviewQueueFlags` returns `prefetchCap: 0` unless `snapshotFirst` is true, so prefetch can never run without snapshot-first; the stale/read-only guard is additionally a property of every snapshot-painted pool entry (Story 3.4a/3.1b), so no combination of the eight flag states exposes an input-accepting stale Terminal (matrix test in Story 5.1).
  - The lazy default tab (Story 3.2) has no flag of its own: it is part of the dense layout and gated by `review_queue_dense_layout`. Total flags: exactly three. All parsed once by `resolveReviewQueueFlags` (Story 4.1).
  - Metric instrumentation (Story 1.1) is ungated (observation only).
- **Rollback**: flip the flag off in Settings -> Features (no rebuild). Flags are read by the web client, cached in `localStorage` (`ssq:flag:*` preload, `web-app/src/lib/features/flagStore.test.ts:104-110`) and apply on the NEXT page load: a tab that is already open keeps the old behavior until reloaded, and already-open terminals keep their socket. This applies to all three flags and to soak measurement (Story 5.5: reload every client tab at flip time and discard samples from before the reload). Code revert via PR revert commit.
- **Staged rollout**: owner flips on the owner's own instance after the soak window; defaults flip in a later PR using `docs/how-to/flag-default-flip-pr-template.md` style checklist. Prefetch enabled only after `terminal_ws_pool` evaluation (Story 3.6).

## Unresolved Questions

- [ ] Where does cold-select time go (click-to-mount, hub start, forced redraw, capture, paint)? — blocks Stories 3.4, 3.6 (and conditional 3.7, 3.4x) — owner: Story 1.3 (baseline spike)
- [ ] Is there a snapshot source that is redacted, fast on a cold select and geometry-compatible with the xterm Terminal? — blocks Stories 3.1 and 3.4 (prewarm needs the same source) — owner: Story 3.0 (spike)
- [ ] Live values of `terminal_ws_pool` and `ghostty_renderer` on the owner's instance — blocks Stories 3.5, 3.6 — owner: Story 1.2
- [ ] Does the ghostty path share the xterm-typed `TerminalPool`? — blocks Story 3.4 (prewarm applicability) — owner: Story 1.2
- [ ] Does the hub first-paint path (`session/streamhub/hub.go`, `server/services/wsconn/connectrpc_websocket.go`) reuse a snapshot cache or always forced-redraw + capture? — blocks Story 3.7 decision — owner: Story 1.3
- [ ] Does the Go detector place an ask snippet in `ReviewItem.context` per `AttentionReason`? — blocks Story 4.2 (proto + server, conditional) — owner: Story 2.1 (read-only audit; decides whether 4.2 runs)
- [ ] Default tab for queue items (terminal vs ask/summary panel) — blocks Story 3.2 — owner: owner via design round R3
- [ ] Layout structure (strip vs lanes, master-detail vs modal on desktop, swipe vs tap) — blocks Stories 4.3-4.9 — owner: owner via design rounds R1-R3
- [ ] Does viewport meta set `viewport-fit=cover`; where is `--viewport-height` set; is `--header-height` zeroed on mobile (the Header hides below 900 px, `components/layout/Header.css.ts:28`; the separate `--header-height: 3.5rem` override at `web-app/src/app/globals.css:177-181` applies at max-width 1024px, so between 900 and 1024 px the Header renders at 3.5rem)? — blocks Story 4.4 — owner: Story 2.1
- [ ] Where do `Enter`/`Shift+Enter` approve and `]`/`[` bind (help text vs code)? — blocks Story 4.6 — owner: Story 4.6 task a (grep audit)
- [ ] Do `queue title/count`, visible tiers and `ReviewQueueNavBadge` agree? — informs design R2 — owner: Story 2.1

## Dependency Visualization

```
E1 Instrumentation                       E2 Design track (wall-clock: owner picks)
 1.1s Go: termlat + client_metrics stages (no deps)
 1.1 SelectToReady recorder (needs 1.1s) -+   2.1 Measure + audits (spike)
 1.2 flag/renderer facts spike -+            |
 1.3 Baseline + attribution ----+--> 3.G go/no-go gate (also feeds 5.4, 5.5 harness)    R1 structure -> owner pick
        |                                     R2 row/info -> owner pick
        |                                     R3 detail/default tab/mobile -> owner pick
        |                                     R4 final hi-fi + a11y spec -> owner pick
        v                                           |
E3 Latency                                           v
 3.0 snapshot-source spike (no deps; before 3.1/3.4)
 3.1 Snapshot-first (needs 1.1, 3.0, 4.1)      E4 Dense layout (flag review_queue_dense_layout)
 3.2 Lazy default tab (needs R3)               4.1 flag registration (no deps; can start at once)
 3.3 Remount/key audit + lift (needs 1.3)      4.2 [conditional] ask snippet proto+server (needs 2.1)
 3.G go/no-go (needs 1.2, 1.3): GO -> 3.4 first; NO-GO -> 3.4x ADR + 3.7 design lead
 3.4 pool.prewarm + prefetch hook (needs 3.G GO,  4.3 seam: Row/Strip/LaneChip skeletons (needs 4.1, R1+R2)
     3.0, 3.1, 3.3 verdict; Terminal-only)                                 4.4 viewport + compact header (needs 4.1, 2.1, R1)
 3.5 central visibility + active-resize gate   4.5 row content (needs 4.3, R2, [4.2])
     (needs 3.4 design, can run parallel)      4.6 roving tabindex + keys + a11y (needs 4.3)
 3.6 terminal_ws_pool evaluation (needs 1.2)   4.7 detail header / mobile actions + action tray (needs R3, 4.1)
 3.4x [conditional] stream registry (needs 3.3, 3.4 data)  4.8 [optional polish, only if R3 picks it] history replace for step nav
 3.7 [conditional] server prewarm (needs 3.G NO-GO or 3.4e data;     4.9 AskPanel, independent of DefaultTab (needs 4.3, R3)
     design note leads when NO-GO)
        |                                            |
        +-----------------+--------------------------+
                          v
E5 Rollout: 5.1 e2e + unit gates | 5.2 docs + registry | 5.3 device checklist run |
            5.4 dashboards | 5.5 owner soak + flag flips
```

---

## Phase 1: Evidence (E1 and E2 start together)

### Epic 1: Instrumentation first
**Goal**: A click-anchored, warm/cold-labelled metric exists and a baseline is captured before any latency change ships.

#### Story 1.1s: Go enums for the select-to-ready stages (prerequisite of 1.1)
**As the** maintainer, **I want** the server to accept the new browser stages, **so that** the beacon is not silently normalized to `unknown` and the baseline, 3.6 evaluation and 5.4 dashboard have data.
**Acceptance Criteria**:
- Seven new stage constants in `internal/termlat/termlat.go` (`select_ready_cold`, `select_ready_snapshot`, `select_ready_warm`, `select_to_mount`, `mount_to_connect`, `connect_to_first_data`, `first_data_to_paint`) are returned unchanged by `NormalizeStage`; all others still map to `unknown`.
  - *Given* each of the seven names, *When* `NormalizeStage` runs, *Then* it returns the name; *Given* `select_ready_bogus`, *Then* it returns `unknown`.
- `clientTermStages` in `server/analytics/client_metrics.go` whitelists exactly those seven (browser may not write server stages), and `observeTermLatency` records them within the `maxTermLatencyMs` cap.
  - *Given* a beacon `{stage: select_ready_cold, duration_ms: 295}`, *When* ingested, *Then* the rolling window for that stage has one sample; *Given* a beacon with stage `echo_server`, *Then* it is still rejected.
- Label cardinality is unchanged: no new label key or value set is added to `termlat.Labels`, so series count grows by at most 7 stages x existing `backend`/`listener` values.
  - *Given* the Prometheus registration test, *When* run, *Then* the label names are identical to main and the stage set size is main + 7.
- Reference doc updated with the seven stages and the statement that `origin`/`renderer`/`ws_pool`/`viewport` are not labels.
**Files**: `internal/termlat/termlat.go`, `internal/termlat/termlat_test.go`, `server/analytics/client_metrics.go`, `server/analytics/client_metrics_test.go`, `docs/reference/terminal-latency-telemetry.md`
##### Task 1.1sa: Add stage constants, extend `NormalizeStage`, `clientTermStages`; table tests incl. rejection cases (S)
##### Task 1.1sb: Verify with a manual-instance beacon that `/actuator/terminal-latency` shows the new stages; record output in findings-1.2.md (XS)

#### Story 1.1: Click-anchored `SelectToReady` metric
**As the** operator/maintainer, **I want** select-to-ready latency recorded per selection with warm/cold labels, **so that** every later change is judged against a baseline and a warm hit is never counted as cold.
**Acceptance Criteria**:
- A selection stamps `selectedAt` at the event (click, j/k step, next/prev, auto-advance, deep link) and the sample ends at first correct paint of that session's terminal, not WS open.
  - *Given* a `ReviewItem` for session `sess-42` at queue index 3 and an empty pool, *When* the operator clicks the row, *Then* exactly one `select_ready_cold` beacon is emitted with a value >= the existing `ttfp_first_paint` for that mount, the console debug line shows `origin=click`, and no session id appears in any beacon field.
- A revisit within the 8-entry pool is classified correctly.
  - *Given* `sess-42` visited 10 s ago and still in the `TerminalPool` LRU, *When* the operator presses Shift+ArrowRight then Shift+ArrowLeft back to it, *Then* the second sample is a `select_ready_snapshot` or `select_ready_warm` beacon (never `select_ready_cold`) and the console line shows `origin=step`.
- Stage splits sum to the total within 5 ms.
  - *Given* a cold selection with stage stamps `select_to_mount=120`, `mount_to_connect=60`, `connect_to_first_data=95`, `first_data_to_paint=20`, *When* the sample is emitted, *Then* `select_ready_cold` is 295 ms +/- 5 and the four split-stage beacons are emitted.
- Beacons use only the Story 1.1s stage enum; warm class is carried by which `select_ready_*` stage fires, and `origin`/`renderer`/`ws_pool`/`viewport` are console-only.
  - *Given* 50 selections across 30 sessions, *When* samples are flushed, *Then* every beacon `stage` is one of the seven Story 1.1s names, no beacon field carries a session id, and `origin`/`renderer`/`ws_pool`/`viewport` appear only in the console debug line.
- Lazy-tab selections (Story 3.2/4.9): selecting an item whose terminal tab is not shown emits no `select_ready_*` sample until "Open terminal" is tapped (the ask panel paints from row data, so no latency metric applies to it); the baseline (Story 1.3) therefore covers terminal-first selections only.
**Depends on**: Story 1.1s.
**Files**: `web-app/src/lib/telemetry/terminalLatency.ts`, `web-app/src/lib/telemetry/selectToReady.ts` (new), `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` (new), `web-app/src/lib/telemetry/__tests__/terminalLatency.test.ts` (extended for the seven new `TermLatencyStage` union members), `web-app/src/app/review-queue/page.tsx`, `web-app/src/components/sessions/TerminalOutput.tsx`, `docs/reference/terminal-latency-telemetry.md`

##### Task 1.1a: Define `SelectToReady` types and recorder (S)
- Add `SelectionOrigin`, `WarmClass` and a typestate recorder (`begin(origin)` returns a `Selected` handle whose `mark`/`complete` are only callable in order; duplicate or out-of-order marks are type errors); exhaustive switch helpers; injected clock for tests.
- Files: `web-app/src/lib/telemetry/selectToReady.ts`, `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts`

##### Task 1.1b: Stamp selection events in `page.tsx` via a small hook (S)
- `useSelectTiming(selectedSession)` called from `page.tsx`; stamps `begin` in click/step/auto-advance/deep-link handlers (use the existing refs pattern). Do not alter selection or advance logic.
- Files: `web-app/src/app/review-queue/page.tsx`, `web-app/src/lib/hooks/useSelectTiming.ts` (new)

##### Task 1.1c: Complete the sample from `TerminalOutput` and beacon it (S)
- Hook the existing `ttfp_*` probe stamps into stage marks; determine `WarmClass` from `warmRef` plus stream-attached state; beacon through the existing client telemetry path using the 1.1s stages only. Keep the diff in `TerminalOutput.tsx` within the bound in Tech Debt Disposition.
- Status: `TerminalOutput` classifies only `cold` and `snapshot_then_live` (from `warmRef`). The `warm_hit` producer (a consumed `PrewarmedEntry`) lands with Story 3.4 `prewarm()`; until then `select_ready_warm` has no samples, and the Story 1.3 baseline reports `warm_hit` as 0.
- Files: `web-app/src/components/sessions/TerminalOutput.tsx`, `web-app/src/lib/telemetry/terminalLatency.ts`

##### Task 1.1d: Document the metric (XS)
- Add the metric, labels and stage names to `docs/reference/terminal-latency-telemetry.md`.
- Files: `docs/reference/terminal-latency-telemetry.md`

#### Story 1.2: Resolve flag/renderer facts (spike)
**As the** planner, **I want** the live defaults and code-path facts established, **so that** Stories 3.4-3.6 are designed on facts.
**Acceptance Criteria**:
- A short findings note lists: live `terminal_ws_pool` and `ghostty_renderer` values (read via the flag RPC / Settings on the owner's instance, read-only), whether `GhosttyTerminal` shares `TerminalPool`, whether `viewport-fit=cover` is set, where `--viewport-height` is set.
  - *Given* the owner's instance at `:8543` (read-only GET only), *When* the flag RPC is read, *Then* each of the four facts is recorded with a command or file:line citation, or marked UNVERIFIED with the reason.
**Files**: `project_plans/review-queue-revamp/implementation/findings-1.2.md` (new, working note read by later stories)

##### Task 1.2a: Read flags and trace pool sharing (S)
- Read `useFeatureFlagValue`, `TerminalPool.tsx`, `GhosttyTerminal.tsx`, `rendererPolicy.ts`; read flags with a read-only call; do not change state.
- Files: findings-1.2.md

#### Story 1.3: Baseline capture and cold-time attribution (spike)
**As the** operator, **I want** a measured baseline and a ranked breakdown of cold-select time, **so that** the right latency option is built first.
**Acceptance Criteria**:
- Baseline recorded on a manual instance (ports 62871/62872, private tmux socket) at desktop and 390x844, with a minimum of 60 selections per cell (cell = viewport x warm class), seeded sessions carrying realistic scrollback (a transcript of a real session's size, not empty panes), and a stated maximum coefficient of variation (<= 25% on p50 across two runs) that must hold before any trigger decision; if it does not, collect more samples. Raw per-selection JSON is stored, not only p50/p95, so a decision can be re-derived.
  - *Given* a manual instance with 12 idle seeded sessions in the queue and Story 1.1 merged, *When* the harness clicks through the set repeatedly until each cell has >= 60 samples, *Then* p50/p95 per `select_ready_*` stage and the four split stages, plus the raw JSON, are written to the findings note.
- The harness also records a console-only `terminal_create` mark (Terminal construction time) so Story 3.G can compute the prewarm ceiling.
- The note ranks candidates (remount, fit-on-show, cold hub, forced-redraw resize, mux off, WASM init) and states which Stories 3.x are triggered.
  - *Given* stage p50s of 140/50/260/30 ms, *When* the note is written, *Then* it names `connect_to_first_data` as dominant and marks Story 3.7 PROVISIONALLY TRIGGERED (final call: Task 3.4e), else NOT TRIGGERED, with the threshold stated (> 50% of cold total in server-attributable stages).
- Hub first-paint snapshot-cache question answered from `session/streamhub/hub.go` / `server/services/wsconn/connectrpc_websocket.go`.
  - *Given* the hub path code, *When* read, *Then* the note states reuse or not with file:line.
- The measurement procedure is a committed, reproducible harness (not a throwaway), so Story 5.5 re-runs it identically.
  - *Given* a clean manual instance and the same seed, *When* `scripts/review-queue-latency-check.ts` (Bun + Playwright, run by hand, never in CI, no latency assertions) runs, *Then* it seeds N sessions, clicks through them at desktop and 390x844, reads `/actuator/terminal-latency` before/after, and writes a JSON of p50/p95 per `select_ready_*` stage plus the console-debug `origin`/`renderer`/`ws_pool` values; two runs of the same build agree within the stated noise band recorded in the note.
**Files**: `project_plans/review-queue-revamp/implementation/findings-1.3-baseline.md` (new), `scripts/review-queue-latency-check.ts` (new, committed)

##### Task 1.3a: Write the harness, then run the baseline on a manual instance (M)
- Build to `~/.stapler-squad/manual-builds/manual-1/stapler-squad`, start with `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1`, seed sessions, run selections via Playwright on desktop and a 390x844 emulated viewport; record metrics. Never touch `:8543`.
- Files: findings-1.3-baseline.md

##### Task 1.3b: Read hub first-paint path and write attribution (S)
- Read-only code trace; write ranked attribution and PROVISIONAL trigger decisions for Stories 3.3, 3.4x, 3.6, 3.7 (final 3.7 call is the re-measure checkpoint in Task 3.4e).
- Files: findings-1.3-baseline.md

---

### Epic 2: Design track (iterative design reviews and mockups)
**Goal**: The owner has picked, round by round, the structure, row anatomy, detail/default-tab and mobile behavior, with static HTML mockups (desktop + 390x844) under `project_plans/review-queue-revamp/design/mockups/`. Each round = mockup -> ux-expert review -> owner pick. **The owner pick in each round is a named wall-clock blocker.**

**Owner non-response rule (stop rule)**: after each round's mockup + ux-expert review is presented, if no owner reply is recorded within the checkpoint the owner names when the round is presented (default 3 calendar days, stated in `decision.md`), the implementer records the leading variant (V1 for R1; the variant with the fewest ux-expert BLOCKER/MAJOR findings for R2-R3) as the provisional pick, marks it "provisional, default by stop rule", proceeds with the downstream stories behind their flag (default off, so no user-visible risk), and continues to accept an owner override at any time. R4 sign-off is never defaulted: Epic 4 may build behind the flag against the provisional R3 pick, but flag flips (5.5) need an explicit owner approval. No round blocks indefinitely. **Rework limit**: provisional picks may start only layout-agnostic work (4.1, 4.4, spikes, seam skeletons); content tasks wait for an explicit pick (see Pre-mortem mitigations).

Mockup rules (all rounds): plain HTML/CSS using the ui-html-mockup skill, no framework; each round directory contains `desktop.html` and `mobile-390x844.html` for every variant, plus `review.md` (ux-expert findings) and `decision.md` (owner pick, filled by the owner or recorded from the owner's reply). Mockups use realistic data (20-item queue, mixed reasons: approval, AskUserQuestion, idle, stuck, plan review). Row fields come from `research/features.md` inventory; never invent fields without marking them "needs AskSnippet (Story 4.2)".

#### Story 2.1: Measurements and audits feeding design
**As the** designer, **I want** the real vertical budget and the read-only audits done, **so that** mockups are drawn against facts.
**Acceptance Criteria**:
- Chrome budget at 390x844 measured in a real browser on the manual instance (not CSS-derived).
  - *Given* the manual instance with 0, 1 and 3 inline cards present, *When* the page is rendered at 390x844, *Then* px above the first row and first-row fold position are recorded for each case.
- `--header-height` subtraction while `Header` is hidden below 900 px confirmed or refuted.
  - *Given* a 390 px viewport, *When* computed styles of `.page` are read, *Then* the note states whether 56 px is subtracted for an unrendered header.
- Ask-snippet audit: for each `AttentionReason`, which existing field (`context`, metadata) carries the ask.
  - *Given* the Go detector sources, *When* read (no edits), *Then* a table `reason -> field -> sample text` is produced and Story 4.2 is marked TRIGGERED or NOT TRIGGERED.
- Count consistency (title/count vs tiers vs `ReviewQueueNavBadge`) checked.
  - *Given* a queue with 5 needs-decision and 3 informational items, *When* the three counters are read, *Then* they are recorded and any disagreement listed.
**Files**: `project_plans/review-queue-revamp/design/measurements.md` (new)

##### Task 2.1a: Measure chrome budget and viewport facts (S)
- Files: measurements.md
##### Task 2.1b: Ask-snippet audit of the Go detector, read-only (S)
- Files: measurements.md
##### Task 2.1c: Counter consistency check (XS)
- Files: measurements.md

#### Story 2.2: Design Round R1 - structure and chrome
**As the** operator, **I want** 2-3 structural variants for header/chrome compaction and inline-card handling, **so that** the first queue row and primary action sit above the fold on a phone.
**Acceptance Criteria**:
- Round produces >= 2 variants x {desktop, mobile 390x844}: (V1) single sticky `QueueStrip` + `LaneChip` row; (V2) strip + bottom-tray controls (above BottomNav); optional (V3) desktop master-detail instead of modal.
  - *Given* the 20-item sample queue, *When* `mobile-390x844.html` is opened at 390x844, *Then* top chrome measures <= 25% of 844 px (<= 211 px) in V1 and the first row plus its primary action are visible without scrolling.
- ux-expert review recorded.
  - *Given* the variant files, *When* the ux-expert review runs, *Then* `review.md` lists findings against: 44 px targets, thumb reach, reflow at 320 px, contrast/non-colour severity, reduced motion.
- Owner decision recorded.
  - *Given* the review, *When* the owner replies with a pick (or a merge of variants), *Then* `decision.md` records the pick, rationale, and any changes demanded for R2.
**Files**: `project_plans/review-queue-revamp/design/mockups/r1-structure/{v1,v2,v3}-{desktop,mobile}.html`, `review.md`, `decision.md`

##### Task 2.2a: Build R1 mockups (M)
##### Task 2.2b: ux-expert review of R1 (S)
##### Task 2.2c: Present to owner; record decision [BLOCKER: owner pick] (XS)

#### Story 2.3: Design Round R2 - row anatomy and information
**As the** operator, **I want** row variants showing reason, ask, age and severity at a glance, **so that** typical items are triaged without opening the terminal.
**Acceptance Criteria**:
- >= 2 row variants rendered for every reason type (approval, question, idle, stuck, task-complete, plan review) at desktop and 390x844; fixed row height with line-clamp.
  - *Given* the 20-item sample queue and the chosen R1 structure, *When* the mobile mockup is opened, *Then* at least 5 rows are visible in the viewport and each row is >= 44 px tall as one target.
- Field decisions recorded with the severity rule kept (unknown severity shows "Severity not recorded", never Low).
  - *Given* an item with empty `risk_level`, *When* the mockup row renders, *Then* it shows "Severity not recorded" text plus an icon (not colour alone).
- Rows needing data not present are marked "needs AskSnippet".
  - *Given* an idle item with no existing ask field, *When* the row is drawn, *Then* the ask line is annotated with the audit result from Story 2.1.
**Files**: `project_plans/review-queue-revamp/design/mockups/r2-rows/*.html`, `review.md`, `decision.md`

##### Task 2.3a: Build R2 mockups (M)
##### Task 2.3b: ux-expert review of R2 (S)
##### Task 2.3c: Owner decision [BLOCKER: owner pick] (XS)

#### Story 2.4: Design Round R3 - detail, default tab, mobile navigation
**As the** operator, **I want** variants for the detail view and default tab, **so that** triage does not always pay for a terminal.
**Acceptance Criteria**:
- Variants: (D1) ask/summary-first with "Open terminal" button; (D2) terminal-first with snapshot-first paint; (D3) split ask panel + terminal. Mobile: prev/next placement, one-handed reach, dismiss/undo affordance, swipe as accelerator only.
  - *Given* the R2 row and a sample approval item, *When* the mobile mockup opens at 390x844, *Then* the primary action (Approve/Deny or Answer) is reachable in the bottom third above the BottomNav and a single pointer alternative to any swipe exists.
- Decision states `DefaultTab` explicitly.
  - *Given* the owner pick, *When* `decision.md` is written, *Then* it states `DefaultTab` = `terminal` | `summary`/ask panel | split, and whether step navigation uses `replace` instead of `push`.
- Edge states drawn: empty "All clear", offline/stale, item vanished ("Resolved elsewhere" + undo), terminal connecting with ask panel usable.
  - *Given* each edge state, *When* mockups are opened, *Then* every state has a desktop and mobile frame.
**Files**: `project_plans/review-queue-revamp/design/mockups/r3-detail/*.html`, `review.md`, `decision.md`

##### Task 2.4a: Build R3 mockups incl. edge states (M)
##### Task 2.4b: ux-expert review of R3 (S)
##### Task 2.4c: Owner decision [BLOCKER: owner pick] (XS)

#### Story 2.5: Design Round R4 - final hi-fi spec and accessibility contract
**As the** implementer, **I want** a single final mockup set and spec table, **so that** Epic 4 has no open design questions.
**Acceptance Criteria**:
- Final mockup (desktop + mobile) merges the picks, with a spec table: token usage, heights, breakpoints (`outer 390`, `md 768`, header hide 900), keyboard map (j/k, Enter, `]`/`[`, Shift+arrows; desktop only; inactive while terminal/input has focus), `aria` roles (list + roving tabindex), reduced-motion behavior.
  - *Given* the final mockup, *When* axe is run on the static HTML, *Then* zero WCAG AA violations are reported.
- A second ux-expert pass is scoped to previously raised items only (stop rule).
  - *Given* `review.md` from R1-R3, *When* R4 review runs, *Then* every earlier finding is marked resolved/declined with a reason.
- Owner sign-off recorded.
  - *Given* the final set, *When* the owner approves, *Then* `decision.md` says "approved for implementation".
**Files**: `project_plans/review-queue-revamp/design/mockups/r4-final/*.html`, `project_plans/review-queue-revamp/design/spec.md`, `review.md`, `decision.md`

##### Task 2.5a: Build final mockup and spec (M)
##### Task 2.5b: Scoped ux-expert review + axe on the static HTML (S)
##### Task 2.5c: Owner sign-off [BLOCKER: owner pick] (XS)

---

## Phase 2: Terminal-load latency (E3)

### Epic 3: Latency (flag-gated; order from `research/architecture.md` section 4: A+E first, then B, D only if data demands, unless Story 3.G says NO-GO)
**Goal**: Move click/j-k advance to first usable terminal paint to p50 < 300 ms for the next item, p95 < 1 s (targets finalized from Story 1.3 baseline). **The metric may be reachable only through Story 3.4x or 3.7** (Terminal-only warming hides Terminal creation and snapshot paint, not `connect_to_first_data`); Story 3.G decides the order before Epic 3 spends effort.

#### Story 3.G: Prewarm go/no-go gate (between Story 1.3 and Story 3.4; pre-mortem P1 #1)
**As the** planner, **I want** the achievable prewarm gain computed from the baseline before building it, **so that** Epic 3 does not exhaust its budget on a step that cannot reach the target.
**Depends on**: 1.2 (ghostty pool-sharing result), 1.3 (baseline with `terminal_create` mark). Owner: the implementer of Story 1.3; recorded in `findings-1.3-baseline.md`.
**Acceptance Criteria**:
- The note computes `ceiling_gain = select_to_mount_p50 + terminal_create_p50` (the cost Terminal-only prewarm can remove) and `predicted_warm_p50 = cold_p50 - ceiling_gain`, per viewport.
  - *Given* cold p50 = 420 ms, `select_to_mount` = 60, `terminal_create` = 40, *When* the gate runs, *Then* `predicted_warm_p50` = 320 ms and the verdict is NO-GO (> 300) with the numbers shown.
- Verdict rule: GO only if `predicted_warm_p50 < 300 ms` AND the ghostty path shares `TerminalPool` (or the owner's instance has `ghostty_renderer` off) per Story 1.2; otherwise NO-GO.
  - *Given* Story 1.2 finds `GhosttyTerminal` does not share the pool and the owner's `ghostty_renderer` is on, *When* the gate runs, *Then* the verdict is NO-GO regardless of the arithmetic.
- On NO-GO: Epic 3 re-orders to lead with the Story 3.4x ADR and the Story 3.7 design note (both with the sizing below), Story 3.4 is demoted to a small follow-up (cheap-wins only: `prewarm` kept only if it still helps `snapshot_then_live`), and the plan's success-metric statement is updated to name 3.4x or 3.7 as the path. On GO: Story 3.4 proceeds as written and Task 3.4e remains the final re-measure.
**Files**: `project_plans/review-queue-revamp/implementation/findings-1.3-baseline.md`
##### Task 3.Ga: Compute ceiling, apply the rule, record verdict and re-ordered wave plan (XS)


#### Story 3.0: Snapshot-source spike (before 3.1 and 3.4)
**As the** planner, **I want** the snapshot source verified, **so that** 3.1 and 3.4 are not built on a hook that does not fit.
**Acceptance Criteria**:
- Findings note answers, with file:line or command output: (a) where redaction happens for `useTerminalSnapshot` data (hook has none; `web-app/src/lib/hooks/useTerminalSnapshot.ts`), (b) the real line count (hook uses `LAST_N_LINES = 20`, 5 s module cache; the old 40-line figure is wrong), (c) cache hit rate for a queue-card selection on the manual instance, (d) whether the ANSI->HTML frame can be written to an xterm `Terminal` as a full-pane snapshot (`ANSI_SNAPSHOT_PREFIX` path in `TerminalStreamManager.ts`) with correct cols/rows, or whether a different source (the stream's own first snapshot) is required.
  - *Given* the manual instance with 12 queue cards, *When* a card's session is selected, *Then* the note records hit/miss, redaction owner and geometry result, and states which of {hook as-is, xterm-geometry snapshot RPC, no cold placeholder} Story 3.1 uses.
- Rule fixed by the note: the cold placeholder is shown ONLY when a cache entry already exists (never an extra RPC on the select path); prewarm (3.4) uses the same source and the same rule, with one bounded fetch per `WarmTarget`.
**Files**: `project_plans/review-queue-revamp/implementation/findings-3.0-snapshot-source.md` (new)
##### Task 3.0a: Trace redaction, cache and geometry; write the note (S)

#### Story 3.1: Snapshot-first paint (flag `review_queue_snapshot_first`)
**As the** operator, **I want** the last-known frame shown immediately while the live stream attaches, **so that** stepping through the queue feels instant.
**Acceptance Criteria**:
- Revisit of a pooled session paints the populated Terminal content at once and is labelled `snapshot_then_live`, with no loading overlay.
  - *Given* `TerminalPool` holds a populated entry for `sess-42` and `review_queue_snapshot_first=on`, *When* the operator selects `sess-42`, *Then* terminal content is visible in the first frame after mount and a `select_ready_snapshot` beacon is emitted.
- First (cold) visit uses the Story 3.0-approved snapshot source as a placeholder only when a cache entry already exists.
  - *Given* no pool entry for `sess-77` but a cached snapshot (5 s TTL, 20 lines per 3.0), *When* selected, *Then* the placeholder shows within one render and is replaced by the live frame on first paint.
- `StaleFrame` is visibly marked and read-only until live attach; keystrokes are not sent. The guard is a property of the pool entry (any snapshot-painted Terminal, including a `PrewarmedEntry`), enforced in `TerminalPool`/`warmPolicy.ts`, independent of `review_queue_snapshot_first`.
  - *Given* a `StaleFrame` on screen with live attach pending, *When* the operator types `y`, *Then* no bytes are sent to the session and the "syncing" affordance remains until `first_data_to_paint` completes.
- Flag off = exact current behavior.
  - *Given* `review_queue_snapshot_first=off`, *When* any session is selected, *Then* existing `TerminalOutput` tests pass unmodified and a DOM snapshot of the loading overlay equals main's.
- Secret handling: redaction owner and behavior are those established in Story 3.0 (not assumed).
  - *Given* a snapshot of a session whose output contains a token pattern, *When* the placeholder renders, *Then* it matches the redaction behavior recorded in findings-3.0.
**Depends on**: 1.1, 3.0 (its redaction verdict is a hard gate: if no redaction owner is found, 3.1 and 3.4 do not render snapshot content), 4.1 (flag registration; this story does not edit `feature_flag_specs.go`). `StaleFrame` is a discriminated union `{kind:"stale"} | {kind:"live"}`; input is accepted only on `live`.
**Files**: `web-app/src/components/sessions/TerminalOutput.tsx`, `web-app/src/lib/hooks/useTerminalSnapshot.ts`, `web-app/src/components/sessions/StaleFrameOverlay.tsx` (new), `web-app/src/components/sessions/StaleFrameOverlay.css.ts` (new), `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` (new)

##### Task 3.1a: (removed; flag registration is Story 4.1 only, 3.1 depends on it)
##### Task 3.1b: `StaleFrameOverlay` + read-only guard + syncing affordance (S)
##### Task 3.1c: Wire `warmRef`/snapshot placeholder into `TerminalOutput` loading state, flag-gated (M)
##### Task 3.1d: Tests with fake timers incl. input-blocked and flag-off identity (S)

#### Story 3.2: Lazy default tab choice (gated by `review_queue_dense_layout`; no separate flag, per design R3)
**As the** operator, **I want** the queue to open on the tab R3 picked, **so that** items decidable from the ask never pay for a terminal. This story keeps only the default-tab choice and on-demand terminal connect; the ask panel itself (paint from row data, in-place actions, terminal-unavailable state) is Story 4.9 and works regardless of `DefaultTab`.
**Acceptance Criteria**:
- When R3 picks a non-terminal `DefaultTab`, the queue passes it to `SessionDetail` and the terminal stream does not connect until the terminal tab is shown (or after the prefetch policy warms it).
  - *Given* `DefaultTab=summary` and a selected approval item, *When* the modal opens, *Then* no terminal WebSocket is opened for that session and the ask panel is visible.
- "Open terminal" connects on demand and records one `select_ready_cold` (or `select_ready_snapshot`/`select_ready_warm` if the Terminal is pooled) sample, console line `origin=click`.
  - *Given* the ask panel open, *When* the operator taps "Open terminal", *Then* the terminal tab shows and exactly one `select_ready_*` sample is emitted.
- If R3 picks terminal-first, this story reduces to keeping `initialTab="terminal"` and is closed with a note.
  - *Given* `decision.md` = terminal-first, *When* the story is evaluated, *Then* `page.tsx:407` is unchanged and the story is marked N/A with the decision cited.
**Files**: `web-app/src/app/review-queue/page.tsx`, `web-app/src/components/sessions/SessionDetail.tsx`, `web-app/src/components/sessions/SessionDetailView.tsx`, `web-app/src/components/sessions/__tests__/SessionDetail.defaultTab.test.tsx` (new)

##### Task 3.2a: Parameterize queue `initialTab` from flag + design decision (S)
##### Task 3.2b: On-demand terminal connect when the terminal tab is shown (M)
##### Task 3.2c: Tests (S)

#### Story 3.3: Remount audit and keyed-subtree lift
**As the** maintainer, **I want** to know what the `key={selectedSession.id}` remount costs and remove it only if it is worth it, **so that** the pooled Terminal re-docks instead of rebuilds without breaking focus/auto-advance.
**Acceptance Criteria**:
- Audit lists every effect inside `SessionDetail`/`SessionDetailView` that assumes mount = new session, with a verdict per effect (safe/needs reset).
  - *Given* the two components, *When* audited, *Then* a table `effect -> assumption -> reset needed` is appended to findings-1.3-baseline.md.
- Change is made only if React Profiler/`select_to_mount` shows remount > 25% of cold total (threshold from Story 1.3); otherwise story closes with measurements.
  - *Given* `select_to_mount` p50 = 40 ms of a 290 ms cold total (14%), *When* evaluated, *Then* the key is left and the story is closed with the numbers.
- If changed: existing auto-advance, focus and owner-action tests pass unmodified.
  - *Given* the lift is implemented, *When* `ReviewQueueContent.auto-advance`, `ReviewQueue.focus`, `ReviewQueue.ownerAction` run, *Then* all pass without edits to their assertions.
- The verdict (key stays / key lifted) is written into findings-1.3-baseline.md and is a hard input to Story 3.4. Terminal-only prewarm (ADR-040 decision 2) works under either verdict because `TerminalPoolProvider` sits above the remount boundary, but 3.4's tests run under the recorded verdict.
**Files**: `web-app/src/app/review-queue/page.tsx`, `web-app/src/components/sessions/SessionDetail.tsx`, `web-app/src/components/sessions/SessionDetailView.tsx`

##### Task 3.3a: Effect audit + profile (M)
##### Task 3.3b: [conditional] Reset effects keyed on session id; drop `key` (M)

#### Story 3.4: `TerminalPool.prewarm` and `useReviewQueuePrefetch` (flag `review_queue_prefetch`), Terminal-only warming
**As the** operator, **I want** the next 1-2 queue items' terminals created and populated after the current one is ready, **so that** j/k stepping paints content at once, without extra streams.
**Scope decision (BLOCKER resolution, ADR-040 decision 2)**: a prefetched stream has no possible owner today. `TerminalPool` deliberately owns only the xterm `Terminal`, not the stream (`web-app/src/lib/terminal/TerminalPool.tsx:20-37`: moving the WebSocket, `TerminalStreamManager` and resync/flow-control state was judged too high-risk because `TerminalOutput.tsx` is ~2500 lines built on one component's lifetime); `useTerminalStream` (`web-app/src/lib/hooks/useTerminalStream.ts`, effects at :264/:278/:308/:872/:890) lives inside the mounted `TerminalOutput`, which `page.tsx:403` (`key={selectedSession.id}`) remounts on every selection. So prefetch is descoped to **Terminal-only warming**: `prewarm(sessionId)` creates the pooled Terminal entry and writes one snapshot frame (Story 3.0 source); the live stream still attaches at mount via the existing path. There is no prefetched WebSocket, hence no stream nonce, no stream-count pressure signal and no stream teardown to own. `warm_hit` is redefined (Glossary): a docked `PrewarmedEntry`. **Fallback**: if Story 1.3/3.4e data shows `connect_to_first_data` dominant and Terminal-only warming misses the target, run conditional Story 3.4x (a non-React `WarmStreamRegistry` in `web-app/src/lib/terminal/` with `adopt(sessionId)`/`release`, called from `useTerminalStream` adopt-or-connect; hard-depends on Story 3.3's `key=` verdict and needs its own ADR) instead of widening this story.
**Depends on**: 3.G (GO verdict; on NO-GO this story is demoted per 3.G), 1.3 (attribution), 3.0 (snapshot source and redaction verdict), 3.1, 3.3 verdict, 4.1 (flags).
**Acceptance Criteria**:
- Warm set is bounded and centrally enforced.
  - *Given* a queue of 30 items and cap N=2 (+ prev 1), *When* the operator selects item 5, *Then* the debug `warm_set_size` never exceeds 3 and at most 3 prewarmed entries and at most 2 concurrent snapshot fetches exist.
- Prefetch starts only after the current terminal is ready and settles after auto-advance; the "settled" signal is an explicit event exported by the selection hook, not timer inference (also correct if Story 4.8 switches step navigation to `replace`).
  - *Given* the operator dismisses item 5 (auto-advance on, 300 ms delay), *When* the double-advance window (explicit dismiss + external-delete effect) elapses, *Then* the `WarmTarget` is computed once, from the post-advance index, and no entry is prewarmed for the removed item.
- Rapid j/k cancels in-flight prefetch.
  - *Given* the operator presses `]` 6 times within 500 ms, *When* the sequence ends, *Then* prefetches for intermediate items are cancelled (`prewarm_outcome=cancelled`) and only the final `WarmTarget` set is warm.
- Skips under pressure; the pressure signal is defined here: `document.hidden`, `navigator.connection.saveData`, or the pool already holding >= 6 of `maxSize` 8 entries that are not in the `WarmSet`/pinned. (The mux `maxStreams` HELLO field, `web-app/src/lib/transport/terminal-mux-frame.ts:27`, is not a pool quantity and is not used.)
  - *Given* any condition above, *When* a selection settles, *Then* no prewarm is issued and `prewarm_outcome=skipped_*` is recorded.
- Failure modes (each yields a `prewarm_outcome` and no user-visible error):
  - *Given* the target session is stopped, archived or deleted while its snapshot fetch is in flight (or before), *When* the fetch resolves or errors, *Then* the entry is released, `prewarm_outcome=failed` is recorded and the item is dropped from the `WarmSet`.
  - *Given* the snapshot RPC rejects (auth, rate limit, server error), *When* the rejection arrives, *Then* the entry is released, no retry loop runs for that id until the next `WarmTarget` computation, and `failed` is recorded.
  - *Given* a remote/federated session, *When* the `WarmTarget` includes it, *Then* it is skipped (`skipped_pool_pressure` is not reused; record `failed` with reason `remote` in the console line) unless Story 3.0 shows the snapshot source works for remote sessions.
  - *Given* a snapshot response arrives after the user already selected that session (race with the live stream), *When* it resolves, *Then* it is discarded (request-token mismatch) and never overwrites live content.
- Prewarmed terminals are never `display:none`, send no backend resize for a non-active session, and a late snapshot for session A never writes into session B's Terminal (request token per `prewarm` call, branded `SessionId` keys).
  - *Given* a `PrewarmedEntry` for `sess-43` while `sess-42` is active, *When* the window resizes, *Then* no backend resize RPC is sent for `sess-43`.
- Eviction protection: a `PrewarmedEntry` in the `WarmSet` is not evicted by LRU before use, and is evicted when it leaves the `WarmSet`.
  - *Given* the pool at `maxSize=8` with 2 prewarmed entries, *When* 3 other sessions are visited, *Then* the 2 prewarmed entries remain until they leave the `WarmSet`.
- Superseded by ADR-042: `snapshot_first` no longer gates `prefetchCap`; the cases below that depend on it are void.
- Flag off = exact current behavior; `resolveReviewQueueFlags` yields `prefetchCap` (0 when `review_queue_prefetch` is off OR `review_queue_snapshot_first` is off; with `terminal_ws_pool` off the cap is 1, encoded once there, not in the hook).
  - *Given* `review_queue_prefetch=off`, *When* any selection occurs, *Then* no `prewarm` call is made; *Given* prefetch on, `snapshot_first` off, *Then* cap is 0; *Given* prefetch and `snapshot_first` on and `terminal_ws_pool=off`, *Then* cap is 1.
- Stale/read-only guard on every `PrewarmedEntry` independent of flags: a prewarmed or snapshot-painted Terminal never accepts input until live attach, and each Terminal container carries a `data-session-id` equal to its pool key.
  - *Given* a docked `PrewarmedEntry` with live attach pending (any flag combination reaching it), *When* the operator types `y`, *Then* no bytes are sent; *Given* two interleaved `prewarm` resolutions and selection changes, *Then* every container's `data-session-id` matches the content written (no cross-session write).
- Server side effects are bounded: one snapshot fetch per `WarmTarget`, no stream, so no forced-redraw resize or 80x24 nudge is introduced.
  - *Given* a soak window with the flag on, *When* the echo p95 alert and active-control-mode WARN rate are compared with baseline, *Then* neither increases.
**Files**: `web-app/src/lib/terminal/TerminalPool.tsx`, `web-app/src/lib/terminal/warmPolicy.ts` (new: cap, protection and pressure policy consumed by the pool), `web-app/src/lib/hooks/useReviewQueuePrefetch.ts` (new), `web-app/src/app/review-queue/page.tsx` (call site only), `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` (new), `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` (new). `reviewQueueFlags.ts` is edited only by Story 4.1 (the `prefetchCap` rule lives there). `useTerminalStream.ts` is NOT edited unless 3.4x triggers.

##### Task 3.4-0: Design note (XS) confirming the Terminal-only ownership against 3.3's verdict and 3.0's source; names `TerminalPool` as the sole owner of `PrewarmedEntry` and of its read-only guard; recorded in findings-3.0-snapshot-source.md. **Checklist line**: every read and write of `warmRef` in `TerminalOutput.tsx` and `useTerminalStream.ts` is listed and classified (placeholder-only / live-attach / unrelated) so the `warm_hit` vs `snapshot_then_live` classification in Task 1.1c uses the same definition. Gate for 3.4a.
##### Task 3.4a: `TerminalPool.prewarm(sessionId)` + `PrewarmedEntry` protection and the entry-level read-only guard via `warmPolicy.ts` + tests (M)
##### Task 3.4b: Populate a prewarmed Terminal with one snapshot frame (request token, failure paths, no stream) (M)
##### Task 3.4c: `useReviewQueuePrefetch` (WarmTarget derivation from the selection hook's settled event, cancel, skip rules, idle scheduling), fake-timer tests incl. failure ACs (M)
##### Task 3.4d: Wire into `page.tsx` behind `review_queue_prefetch` (hook-shaped diff); debug counters (S)
##### Task 3.4e: Re-measure checkpoint (S): rerun the Story 1.3 harness with 3.1 and 3.4 on; write the FINAL decision for Stories 3.7 and 3.4x using the stated thresholds (server-attributable stages > 50% of cold total, or `connect_to_first_data` dominant and p50 target missed). This is the single decision point (owner: the implementer of 3.4).

#### Story 3.4x: [CONDITIONAL on Task 3.4e] `WarmStreamRegistry` for prefetched streams
Runs only if 3.4e marks it TRIGGERED. Needs its own ADR before code and a re-estimate; hard-depends on Story 3.3's `key=` verdict (adopt semantics differ if the subtree remounts). Sketch: non-React registry holding `{SessionId -> stream handle + nonce}`, `adopt` from `useTerminalStream` on mount, `release` on `WarmSet` exit, resync/flow-control gate state (`resyncGate.ts`) stays with the stream handle. Acceptance criteria are written in that ADR. **Draft sizing** (cost classes): ADR (S) + registry core with `adopt`/`release` (M) + `useTerminalStream` adopt-or-connect and nonce (M) + resync-gate and teardown on `WarmSet` exit (M) + tests incl. 3.3 `key=` verdict variants (M) = 1S + 4M, about 575k CU before the verification multiplier. Wave: after 3.G NO-GO it leads Epic 3 (ADR first); on GO it waits for Task 3.4e.

#### Story 3.5: Central visibility listener and active-session resize gate
**As the** maintainer, **I want** one visibility listener and a resize gate, **so that** N warm terminals do not cause resync stampedes or resize fights.
**Acceptance Criteria**:
- One `visibilitychange` listener marks warm entries stale; only the active terminal resyncs at once; warm ones resync lazily on promotion.
  - *Given* 3 warm terminals and the tab returns from hidden, *When* `visibilitychange` fires, *Then* exactly 1 resync request is sent (active), and the 3 warm entries are marked stale.
- Promote-from-warm after hidden longer than the threshold forces a full snapshot resync.
  - *Given* a warm entry hidden for 60 s, *When* promoted to active, *Then* a full snapshot resync is requested before it accepts input.
- Backend resize dedupe on integer cols/rows delta.
  - *Given* a container jitter of 1 px that does not change integer cols/rows, *When* ResizeObserver fires, *Then* no resize RPC is sent.
- Flag-off path: the existing per-terminal visibility behavior (`project_plans/terminal-visibility-resync`) stays in force whenever `review_queue_prefetch` is off; the central listener and resize gate are active only with the flag on, so "off = current behavior" holds.
  - *Given* `review_queue_prefetch=off`, *When* visibility changes, *Then* the existing visibility tests pass unmodified.
**Files**: `web-app/src/lib/terminal/TerminalPool.tsx` (hooks into `warmPolicy.ts`, no new logic inline), `web-app/src/lib/terminal/warmPolicy.ts`, `web-app/src/lib/hooks/useTerminalStream.ts`, `web-app/src/lib/terminal/__tests__/TerminalPool.visibility.test.tsx` (new)

##### Task 3.5a: Central visibility owner in the pool (M)
##### Task 3.5b: Active-session gate for resize + integer-delta dedupe (S)
##### Task 3.5c: Tests (add `ResizeObserver` mock; jsdom has none) (S)

#### Story 3.6: Evaluate and enable `terminal_ws_pool` for prefetch
**As the** operator, **I want** the WS pool evaluated against prefetch load, **so that** warming N streams costs one handshake budget, not N.
**Acceptance Criteria**:
- Evaluation report compares per-stream vs pooled `select_ready_cold|snapshot|warm` for cold and prefetch on the manual instance, using the Story 1.1s stages.
  - *Given* manual instances with `terminal_ws_pool` off then on, *When* the same 12-item click-through runs, *Then* p50/p95 per `select_ready_*` stage are tabulated and the recommendation is stated.
- Caveat captured: flag read per new stream, 30 s refresh, open terminals keep old socket until reconnect; same applies to all three review-queue flags (cached in `localStorage`, next page load).
  - *Given* a mid-session flip, *When* tested, *Then* the report records behavior of already-open terminals.
- Enabling on the owner's instance is an owner action (flag flip), not a code change.
  - *Given* the report, *When* the owner approves, *Then* the owner flips `terminal_ws_pool` via Settings -> Features and Story 5.5 tracks it.
**Files**: `project_plans/review-queue-revamp/implementation/findings-3.6-ws-pool.md` (new)

##### Task 3.6a: Run pooled vs per-stream comparison and write report (M)

#### Story 3.7: [CONDITIONAL on Story 1.3] Server-side prewarm for queue head
**As the** operator on a slow link, **I want** hubs for the queue head held warm server-side, **so that** cold-hub and capture cost is hidden.
Runs only if Task 3.4e (the single decision point, after 3.1 and 3.4 are measured; Story 1.3's verdict is provisional only) marks it TRIGGERED (server-attributable stages > 50% of cold total). Otherwise closed N/A with the numbers.
**Acceptance Criteria**:
- Hub warm-hold keeps a hub for queue-head items beyond the 5 s `DefaultHubTeardownGrace`, bounded to <= 3 sessions, released when the item leaves the head.
  - *Given* item `sess-43` becomes queue head and no client is attached, *When* 20 s elapse, *Then* its hub is still alive and the warm-hold gauge is 1; *When* it leaves the head, *Then* the hub tears down within the normal grace.
- No change to the review gate or detection logic (requirements out of scope).
  - *Given* the diff, *When* reviewed, *Then* no file under the detector/gate paths changes.
**Files**: `session/streamhub/hub.go`, `session/streamhub/warmhold.go` (new), `session/streamhub/warmhold_test.go` (new), `server/services/wsconn/connectrpc_websocket.go`

##### Task 3.7a: Design note (S) + hold/release API in `streamhub` (M)
##### Task 3.7b: Subscribe to queue head events at the composition root; gauge (M)
##### Task 3.7c: Race/lifecycle tests with a fake clock, mutation checks (S)
**Draft sizing**: 2M + 2S, about 370k CU before the verification multiplier. On 3.G NO-GO the design note (3.7a first half) leads Epic 3 alongside the 3.4x ADR. Backend work here is allowed by requirements as conditional (see `requirements.md` scope note) and is not a review-gate or detection change.

---

## Phase 3: Dense layout (E4)

### Epic 4: Dense layout behind `review_queue_dense_layout`
**Goal**: The owner-approved design (R4) ships behind a live-settable flag, with legacy layout untouched when off.

#### Story 4.1: Flag registration (can start immediately)
**As the** operator, **I want** the three flags live-settable, **so that** each layer can roll out and back independently. This story is the ONLY editor of `feature_flag_specs.go` and of the web flag constants; Stories 3.1, 3.2, 3.4 and 4.x depend on it (no other story registers or re-reads raw flags).
**Acceptance Criteria**:
- `review_queue_dense_layout`, `review_queue_prefetch`, `review_queue_snapshot_first` appear in Settings -> Features, default off, and flipping applies on next page load.
  - *Given* a fresh instance, *When* Settings -> Features is opened, *Then* the three flags are listed with Default: off and a description naming "Read by the web client; applies on next page load".
- Web reads go through one boundary parser `resolveReviewQueueFlags(flags): {density: QueueDensityMode, snapshotFirst: boolean, prefetchCap: 0|1|2}` (encodes "cap 1 when `terminal_ws_pool` off" once), built on the repo's existing flag-reader pattern (`resolveFlagValue`/store hooks as in `web-app/src/lib/features/sessionMultiPr.ts`; Task 4.1a confirms the exact `useFeatureFlagValue` signature before use) with fallback false.
  - *Given* the flag RPC is unreachable, *When* the page renders, *Then* all three read false (legacy path).
- Config-surface/registry gates pass.
  - *Given* the specs added, *When* `make registry-generate` and the config-surface tests run, *Then* no diff remains and tests pass.
**Files**: `server/services/flagsvc/feature_flag_specs.go`, `web-app/src/lib/features/flagStore.ts`, `web-app/src/lib/features/reviewQueueFlags.ts` (new), `server/services/flagsvc/*_test.go`

##### Task 4.1a: Add specs (Go) and web constants (S)
##### Task 4.1b: Tests + registry/config-surface regeneration (S)

#### Story 4.2: [CONDITIONAL on Story 2.1 audit] AskSnippet in `ReviewItem`
**As the** operator, **I want** a one-line ask on every row, **so that** idle/stuck items are triageable without opening the terminal.
Runs only if the audit shows no existing field carries an ask for a reason type the owner wants shown. This is a proto + server story; if NOT TRIGGERED the row uses existing `context`/metadata.
**Acceptance Criteria**:
- Additive optional field `ask_snippet` on `ReviewItem`, populated server-side per `AttentionReason` from data the detector already has (no new terminal text parsing client-side; no change to membership/severity logic).
  - *Given* an idle session whose last agent message is "Should I also update the migration?", *When* `ListReviewItems` is called, *Then* `ask_snippet` equals that text truncated to 160 chars, and membership/priority of the item are unchanged vs main.
- Backward compatible: older clients ignore the field; empty means "no snippet".
  - *Given* a client built before the field, *When* it fetches the queue, *Then* it renders as before.
- Redaction: snippet passes through `server/services/secretscan` (the repo's secret-scan kernel), applied in the service layer that builds `ReviewItem`, not in the detector (requirements: no detection changes).
  - *Given* a last message containing `ghp_` token pattern, *When* the snippet is produced, *Then* the token is redacted.
**Files**: `proto/session/v1/types.proto`, `server/services/` (detector/service file named by the audit), `server/services/<reviewqueue handler test>`, `docs/registry/features/*.json` (via `make registry-generate`)

##### Task 4.2a: Proto field + `make proto-gen` (do not commit `gen/`) (S)
##### Task 4.2b: Populate per reason + redaction + tests (M)
##### Task 4.2c: Registry regeneration and RPC gate checks (XS)

#### Story 4.3: Seam components (`QueueDensityMode`, `ReviewQueueRow`, `QueueStrip`, `LaneChip`)
**As the** maintainer, **I want** the new UI as new files with the panel only choosing between them, **so that** `ReviewQueuePanel.tsx` does not grow and the legacy path is untouched.
**Acceptance Criteria**:
- Panel renders legacy markup byte-identically when the flag is off.
  - *Given* `review_queue_dense_layout=off`, *When* the existing `ReviewQueuePanel.test.tsx` runs, *Then* it passes without edits.
- Dense mode renders `QueueStrip`, `LaneChip` row and `ReviewQueueRow` list; `data-testid` contract preserved (`review-item-<id>`, `current-item`, `approve-<id>`, `acknowledge-<id>`).
  - *Given* flag on and an approval item `sess-9`, *When* rendered, *Then* elements with `data-testid` `review-item-sess-9` and `approve-sess-9` exist and `approve-sess-9` click dispatches the same handler as legacy.
- Net line growth of `ReviewQueuePanel.tsx` <= 30 lines (the seam branch only) and of `web-app/src/app/review-queue/page.tsx` <= 60 lines across ALL stories (1.1b, 3.2a, 3.4d, 4.3d, 4.4, 4.6, 4.7, 4.8; call-site edits only, <= 8 lines per story); the dense inline-card replacement lives in a new `QueueDenseChrome.tsx`, not in `page.tsx`. Story 5.1 re-checks both numbers.
  - *Given* the diff, *When* `wc -l` before/after is compared, *Then* growth <= 30.
- No duplicate code with `SessionRow`/legacy rows (jscpd gate).
  - *Given* the new files, *When* `bun run lint:duplicates` runs in `web-app/`, *Then* the ratio stays <= 0.14%.
**Files**: `web-app/src/components/sessions/ReviewQueuePanel.tsx`, `web-app/src/components/sessions/queue/ReviewQueueRow.tsx` (new), `web-app/src/components/sessions/queue/ReviewQueueRow.css.ts` (new), `web-app/src/components/sessions/queue/QueueStrip.tsx` (new), `web-app/src/components/sessions/queue/LaneChip.tsx` (new), `web-app/src/components/sessions/queue/QueueDenseChrome.tsx` (new), `web-app/src/components/sessions/queue/QueueFilterSheet.tsx` (new), `web-app/src/components/sessions/queue/useQueueStatusSlot.ts` (new)

##### Task 4.3a: `QueueDensityMode` + panel seam branch (S)
##### Task 4.3b: `ReviewQueueRow` skeleton with recipe variants, fixed row height + line-clamp (M)
##### Task 4.3c: `QueueStrip` (title, count, oldest age, filter chip, overflow menu) reusing existing filter state hooks (M)
##### Task 4.3d: `LaneChip` row replacing the three inline cards, rendered by new `QueueDenseChrome.tsx` (S)
##### Task 4.3e: Tests with shared fixtures (no copied mock preambles, per jscpd) (S)
##### Task 4.3f: Filter/sort sheet (UX S3, UX-14): `QueueFilterSheet` as bottom sheet on mobile / popover on desktop reusing the existing filter state and URL keys; active-count badge on the strip button, Clear all, Done/Escape closes and returns focus (M). Built under R1/R4's spec.
##### Task 4.3g: Single strip status slot (UX S1/S8, UX-15/16/27): `useQueueStatusSlot` with priority offline > stale ("Showing data from Nm ago" + Retry) > "N new, tap to show"; first-load failure and hidden-by-filter exits (S).

#### Story 4.4: Viewport fixes and queue-mode compact header (ADR-041)
**As the** phone operator, **I want** chrome reduced and the page to use real viewport height, **so that** the first row and primary action are above the fold.
**Acceptance Criteria**:
- Queue-mode compaction applies at **every width** (ADR-041 amended 2026-12-17): the shared `Header` is not mounted at any width (`design/measurements.md` section 3), yet `page.css.ts` subtracts `--header-height` (64 px; 56 px at max-width 1024 px). `QueueModeFrame` sets `--header-height: 0px` on its own wrapper so the page and modal fill the cockpit on desktop, the 900-1024 px band and phones. `Header.tsx` and the global var are untouched; other routes keep main's values. Flag off keeps the legacy calc. Story 1.3's run records a real-browser screenshot at 1440 and 390 confirming no header renders, before this story starts.
  - *Given* dense flag on and a 390x844 viewport, *When* the page renders, *Then* top chrome <= 25% of 844 px (<= 211 px) and the first `ReviewQueueRow` plus its primary action are in the first viewport.
  - *Given* routes `/`, `/rules`, `/triggers` at the same viewport, and the review-queue route at 1280x800, *When* computed `--header-height` is read, *Then* values equal main's.
- Mobile height calc no longer subtracts an unrendered header (if Story 2.1 confirms the bug), and desktop/default `modalContent` uses `var(--viewport-height, 100dvh)` instead of raw `100dvh`.
  - *Given* a 1024x600 landscape tablet with the soft keyboard open (device check, Story 5.3), *When* the modal is open, *Then* the terminal input is not covered; unit test asserts the CSS uses `--viewport-height`.
- Bottom action area uses `padding-bottom: var(--safe-area-bottom)` and sits inside the flex layout, not `position: fixed`.
  - *Given* an iPhone-class viewport with `viewport-fit=cover` (or its absence recorded), *When* rendered, *Then* the primary action is not overlapped by the home indicator.
- No terminal resize RPC fires on header compaction when container height is unchanged.
  - *Given* the dense flag toggled on via reload, *When* the terminal container height is unchanged, *Then* zero resize RPCs are sent.
**Files**: `web-app/src/app/review-queue/page.css.ts`, `web-app/src/app/review-queue/page.tsx`, `web-app/src/components/sessions/queue/QueueModeFrame.tsx` (new), `web-app/src/app/globals.css` (only if Story 1.2/2.1 show `viewport-fit` or var gaps), `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` (new)

##### Task 4.4a: `QueueModeFrame` wrapper setting `--header-height`/layout vars (S)
##### Task 4.4b: Replace raw `100dvh` in `page.css.ts` modal styles with `--viewport-height` and fix the unrendered-header subtraction (S)
##### Task 4.4c: Safe-area bottom handling and keyboard no-resize guard (S)
##### Task 4.4d: Tests, including other-route non-regression (S)
##### Task 4.4e: Compact-layout device smoke gate: 5.3s must pass before Stories 4.5-4.7 merge (XS)

#### Story 4.5: Dense row content
**As the** operator, **I want** each row to show state glyph, title, one-line ask, and age, **so that** I can triage from the list.
**Acceptance Criteria**:
- Row anatomy per R4: reason/state glyph + severity text, title, one-line ask (approval command/file, question text, `AskSnippet`/context for others), "waiting since" age from `detectedAt` (not "Last Activity"), diff chip if nonzero; path/program/branch/tags behind expand or detail.
  - *Given* an approval item with command `rm -rf build/` and `risk_level=HIGH`, detected 7 minutes ago, *When* the dense row renders, *Then* it shows "HIGH", the command line (clamped to 1 line), and "7m" as waiting-since.
- Severity rule preserved: unknown never renders as Low.
  - *Given* empty `risk_level`, *When* rendered, *Then* text "Severity not recorded" appears with an icon.
- Row height is fixed so async fields do not reflow rows.
  - *Given* a row whose PR status arrives 2 s after first paint, *When* the status loads, *Then* the row's height is unchanged (measured in test via layout stub / snapshot of class).
- Single badge system on the row (priority/reason and severity not duplicated).
  - *Given* a row, *When* rendered, *Then* the priority/reason indicator appears once.
- Actions only on focused/expanded row; whole row is one >= 44 px target; secondary actions >= 44 px or in overflow; adjacent targets >= 8 px apart.
  - *Given* a 390 px viewport, *When* axe and a size assertion run, *Then* all interactive elements are >= 44x44 CSS px and no nested-interactive violation is reported.
**Files**: `web-app/src/components/sessions/queue/ReviewQueueRow.tsx`, `web-app/src/components/sessions/queue/reviewRowFields.ts` (new, pure field selection), `web-app/src/components/sessions/queue/useSkipUndo.ts` (new), `web-app/src/components/sessions/queue/queueFeedback.ts` (new: toast/inline-message copy and gating predicates), `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.test.tsx` (new), `tests/e2e/review-queue-edge-states.spec.ts`

##### Task 4.5a: Pure field selector `selectRowFields(item)` per reason, with tests (S)
##### Task 4.5b: Render fields, expand-in-place, fixed height (M)
##### Task 4.5c: Actions on focused row and 44 px targets (S)
##### Task 4.5d: Offline/stale gating and feedback (UX S4/S8, UX-15..19): Approve/Deny disabled with "Needs connection" while offline (and when staleness exceeds the R3 threshold), "Resolved elsewhere" toast + auto-advance, inline "Already handled" (no error styling), inline failure with Retry, pending state blocking double submit (S)
##### Task 4.5e: Skip and Skip all with Undo (UX S9, UX-13): `useSkipUndo`, undo >= 5 s (snackbar mobile / toast desktop; `z` / Ctrl+Z while up), Skip all confirm showing the count, "Can't undo: already resolved", partial-failure report (S)

#### Story 4.6: Roving tabindex, shortcuts and accessibility
**As the** keyboard and screen-reader operator, **I want** the queue to be one tab stop with arrow/j/k movement, **so that** it is operable and announced correctly.
**Acceptance Criteria**:
- Queue is `role="list"` with roving tabindex on row buttons (no nested-interactive); a single tab stop.
  - *Given* 20 rows, *When* the operator presses Tab from above the list, *Then* focus lands on exactly one row and the next Tab leaves the list.
- Arrow/j/k move focus and the highlighted row; inactive while an input/textarea/terminal has focus or `keyCode===229`; `aria-keyshortcuts` set.
  - *Given* terminal focus in the modal, *When* the operator types `j`, *Then* it goes to the terminal and the queue does not move.
- On removal of the focused row, focus moves to the next row, never `body`, and the polite live region announces it.
  - *Given* focus on row 3 of 5 and the item resolves externally, *When* the row is removed, *Then* focus is on the new row 3 and the live region says "Resolved elsewhere".
- `N of M` announcements debounced during rapid stepping.
  - *Given* 6 steps in 500 ms, *When* observed, *Then* the live region updates at most once after the burst.
- Reduced motion: row fade-in/swipe/shimmer wrapped in `prefers-reduced-motion`.
  - *Given* `prefers-reduced-motion: reduce`, *When* a row appears, *Then* no animation class is applied.
- Existing focus, auto-advance and owner-action tests pass unmodified; first-task audit resolves where `Enter`/`Shift+Enter` and `]`/`[` bind.
  - *Given* the three `app/review-queue/__tests__` files, *When* run, *Then* all pass.
**Files**: `web-app/src/lib/hooks/useReviewQueueNavigation.ts`, `web-app/src/components/sessions/queue/useRovingRows.ts` (new), `web-app/src/components/sessions/queue/buildQueueSequence.ts` (new, pure), `web-app/src/components/sessions/queue/QueueShortcutHelp.tsx` (new), `web-app/src/components/sessions/queue/ReviewQueueRow.tsx`, `web-app/src/app/review-queue/page.tsx` (call-site only)

##### Task 4.6a: Grep audit of shortcut bindings; write results in findings (XS)
##### Task 4.6b: `useRovingRows` + list semantics + keyboard guard (M)
##### Task 4.6c: Focus-on-removal, debounced live region, reduced motion (S)
##### Task 4.6d: Tests (a11y with axe in jest, key guard, focus) (S)
##### Task 4.6e: One ordered sequence (UX P3, UX-6): `buildQueueSequence` merges queue, owner-action and plan-review items with a type tag so j/k and auto-advance traverse all of them; non-actable ones show "Open in backlog" (labelled as leaving the page); existing auto-advance/focus/ownerAction tests pass unmodified (S)
##### Task 4.6f: Shortcut help and keys (UX S10, UX-28): `?` overlay listing the R4 key map, `a`/`d`/`s`/`z` on the focused row (after the 4.6a audit confirms bindings), Escape closes help before detail, focus returns to trigger, hidden on mobile (S)

#### Story 4.7: Detail header and mobile navigation compaction
**As the** phone operator, **I want** a single compact detail header with big prev/next and action targets, **so that** the terminal/ask gets the viewport.
**Acceptance Criteria**:
- Queue-only compact detail header variant (prop from the queue): title, `N of M`, prev/next >= 44 px, overflow menu for secondary actions; second tab band collapsed per R3.
  - *Given* a 390x844 viewport and an open detail, *When* rendered, *Then* header + tab band <= the R4 spec height and prev/next are >= 44x44.
- Non-queue pages using `SessionDetailView` are unchanged.
  - *Given* the sessions page detail, *When* rendered with the flag on, *Then* its snapshot/DOM equals main.
- Do not auto-focus the terminal on advance on touch devices.
  - *Given* a touch-primary device and an auto-advance, *When* the next item opens, *Then* `document.activeElement` is not the terminal textarea and the soft keyboard is not raised.
- Swipe, if R3 picked it, is an accelerator only with a visible button alternative and `touch-action: pan-y`; library (if any) in a lazy chunk.
  - *Given* swipe is enabled, *When* the bundle report runs, *Then* initial JS growth <= 1 KB; and every swipe action has a tap equivalent.
**Files**: `web-app/src/components/sessions/SessionDetailView.tsx`, `web-app/src/components/sessions/queue/QueueDetailHeader.tsx` (new), `web-app/src/components/sessions/queue/QueueDetailHeader.css.ts` (new), `web-app/src/components/sessions/queue/QueueActionTray.tsx` (new), `web-app/src/components/sessions/queue/QueueActionTray.css.ts` (new), `web-app/src/app/review-queue/page.tsx` (call-site only)

##### Task 4.7a: `QueueDetailHeader` and injection point in `SessionDetailView` (M)
##### Task 4.7b: No-auto-focus on touch advance + tests (S)
##### Task 4.7c: [conditional on R3] swipe accelerator via lazy-loaded library (M)
##### Task 4.7d: Mobile action tray (UX S7, UX-3/12/36): `QueueActionTray` in the bottom third above BottomNav with prev/next >= 44 px and Approve/Deny separated or confirmed per R3, keyboard-open keeps Send and ask visible via `--viewport-height`, safe-area inset, landscape single-row collapse (M)

#### Story 4.8: [OPTIONAL POLISH, CONDITIONAL on R3] History semantics for step navigation
**As the** phone operator, **I want** Back to leave or close the detail rather than walk the queue, **so that** navigation is predictable.
**Acceptance Criteria**:
- If R3 picks it: next/prev/auto-advance use `router.replace` (via `@/lib/nav`), open uses push (or `pushHistoryMarker`), close returns to `/review-queue`.
  - *Given* the operator opens item A, steps to B then C, *When* Back is pressed once, *Then* the modal closes (one history entry for the detail), not B.
- The prefetch hook's settled event (Story 3.4) still fires once per step under `replace`; Story 3.4's tests are re-run with this change.
- Deep link `?session=` still opens the modal.
  - *Given* `/review-queue?session=sess-42`, *When* loaded, *Then* the modal opens for `sess-42`.
**Files**: `web-app/src/app/review-queue/page.tsx`, `web-app/src/app/review-queue/__tests__/ReviewQueue.history.test.tsx` (new)

##### Task 4.8a: Switch step/advance to `replace`; tests (S)

#### Story 4.9: AskPanel, independent of `DefaultTab`
**As the** operator, **I want** the ask panel to paint at once from row data with in-place actions and a usable terminal-failure state, **so that** triage never waits on the terminal whatever default tab R3 picks (UX P1, P2, S6, UX-5, UX-20).
**Depends on**: 4.3 (seam), R3 pick (layout of the panel); needs no `DefaultTab` decision.
**Acceptance Criteria**:
- On selection the panel paints from the row's data with no network wait and no empty frame, in terminal-first and ask-first modes alike.
  - *Given* `DefaultTab=terminal` and an approval item selected, *When* the detail opens, *Then* the ask panel testid is visible in the first frame while the terminal is still connecting.
- Approve/Deny/Answer/Skip act in place from the panel using the same handlers as legacy.
  - *Given* an approval item, *When* Approve is tapped in the panel, *Then* the legacy approve handler runs once and the item leaves the queue.
- Terminal failure leaves the panel actionable: "Connecting..." then "Terminal unavailable" with Retry.
  - *Given* the terminal WebSocket is blocked, *When* the panel is open, *Then* the terminal region shows "Terminal unavailable" with Retry and Approve remains clickable.
**Files**: `web-app/src/components/sessions/queue/AskPanel.tsx` (new), `web-app/src/components/sessions/queue/AskPanel.css.ts` (new), `web-app/src/components/sessions/SessionDetailView.tsx`, `web-app/src/components/sessions/queue/__tests__/AskPanel.test.tsx` (new)
##### Task 4.9a: Pure panel content selection per reason, reusing `selectRowFields` (S)
##### Task 4.9b: `AskPanel` rendering, in-place actions, injection into the detail via prop (M)
##### Task 4.9c: Terminal connecting/unavailable states with Retry; tests (S)

---

## Pre-mortem mitigations (P2/P3; P1 items are Story 3.G and the flag-interaction rule in Risk Control)

| Pre-mortem # | Mitigation |
|---|---|
| 3 (provisional-pick rework) | Stop-rule defaults may start only layout-agnostic work (4.1, 4.4, spikes, seam skeletons 4.3a). Content tasks (4.3b, 4.5, 4.7, 4.9b) wait for an explicit R2/R3 pick. Present R1-R3 as one combined review session where possible. One override after a seam story merges is re-estimated and reported, not silently absorbed. |
| 4 (weak baseline) | Story 1.3 AC: N >= 60 per cell, realistic scrollback, CV bound, raw JSON. Lazy-tab selections emit no `select_ready_*` until the terminal is opened (Story 1.1 AC), so the baseline covers terminal-first only. |
| 5 (line budgets) | All new logic goes in new files; `page.tsx` and `TerminalOutput.tsx` changes are call sites only (<= 8 lines per story). Budgets are checked per story merge (`git diff --numstat` in each story's DoD), not only in 5.1. Regression tests for double-advance and rapid j/k land before 3.4d and 4.8. One owner worker serializes `page.tsx`. |
| 6 (device) | Task 5.3s early smoke gates 4.5-4.7 (Task 4.4e). |
| 7 (late snapshot / secrets) | `data-session-id` assertion and interleaving test in Story 3.4; 3.0 redaction verdict hard-gates 3.1 and 3.4; prewarmed Terminals are never visible in the DOM before use. |

---

## Phase 4: Rollout, verification, docs (E5)

### Epic 5: Rollout, verification, docs and registry upkeep
**Goal**: Everything is tested to repo gates, documented, and flipped on by the owner after a soak.

#### Story 5.1: Automated test and gate coverage
**As the** maintainer, **I want** unit/e2e coverage for flag on and off, **so that** regressions are caught and CI gates pass.
**Acceptance Criteria**:
- Jest suites for new hooks and components pass with fake timers/injected clock; no real sleeps; `Math.random` pinned where jitter is used.
  - *Given* `cd web-app && bunx jest --no-coverage`, *When* run, *Then* all new tests pass and existing review-queue tests pass unmodified.
- Playwright e2e specs: `// @feature review-queue:triage` header, no `waitForTimeout`, `data-testid`/ARIA locators only, helpers in `tests/e2e/pages/`; mobile viewport via `devices[]` (layout only); no wall-clock latency assertions.
  - *Given* `tests/e2e/review-queue-dense.spec.ts` (name must not contain "gate"), *When* run with the flag on at 390x844, *Then* first row visible above the fold and Approve reachable; with the flag off the legacy layout test still passes.
- Flag matrix (pre-mortem P1 #2): a test iterates all 8 combinations of `review_queue_dense_layout` x `review_queue_prefetch` x `review_queue_snapshot_first` through `resolveReviewQueueFlags` and the terminal pool, asserting (a) `prefetchCap` is 0 whenever `snapshotFirst` is off, (b) input is blocked on every stale or prewarmed Terminal in every combination until live attach, and (c) the all-off state renders and behaves identically to main (existing suites unmodified, DOM snapshot equal).
  - *Given* each of the 8 states, *When* a prewarmed or placeholder-painted session is docked and the operator types `y`, *Then* no bytes are sent until live attach; *Given* all-off, *Then* existing tests pass unmodified.
- Gates: `make lint` (zero-warning web lint), `bun run lint:duplicates` <= 0.14%, bundle report initial JS growth <= 1 KB / total <= 48 KB / lazy <= 4 KB, `route-meta.test.ts` unchanged (no new page), nav facade lint clean, Go tests for `internal/termlat` and `server/analytics`, and the line-growth budgets in Tech Debt Disposition and Story 4.3.
  - *Given* the final branch merged with current `origin/main`, *When* `make ready` and the web gates run, *Then* all pass.
**Files**: `tests/e2e/review-queue-dense.spec.ts` (new), `tests/e2e/review-queue-edge-states.spec.ts` (new), `tests/e2e/pages/ReviewQueuePage.ts` (new or extended), `web-app/src/lib/features/__tests__/reviewQueueFlags.matrix.test.ts` (new), `web-app/src/**/__tests__/*` (from earlier stories)

##### Task 5.1a: e2e page helper + specs flag on/off, incl. edge-state spec (M)
##### Task 5.1c: 8-combination flag-matrix test (S)
##### Task 5.1b: Run all web gates and fix findings; merge `origin/main` before blaming a failure (S)

#### Story 5.2: Docs and registry upkeep
**As the** maintainer, **I want** docs, registry and help text updated, **so that** coverage gates pass and the operator knows the flags.
**Acceptance Criteria**:
- `make registry-generate` run and diffs committed; new components carry `// +feature:` markers in the first 10 lines.
  - *Given* new components, *When* `make registry-diff` runs, *Then* it shows no pending changes.
- Docs: a how-to for the flags and rollback (`docs/how-to/roll-out-review-queue-dense-layout.md`), telemetry reference updated, help text for new keys, and an entry in the CLAUDE.md Reference Documents Index only if the how-to is added.
  - *Given* `make docs-coverage`, *When* run, *Then* no new uncovered feature.
- Planning artifacts (this plan, mockups, decisions, all findings-*.md working notes) committed per `docs/how-to/commit-sdd-planning-artifacts.md`.
  - *Given* the branch, *When* `git status` is checked, *Then* `project_plans/review-queue-revamp/` is tracked.
**Files**: `docs/how-to/roll-out-review-queue-dense-layout.md` (new), `docs/reference/terminal-latency-telemetry.md`, `docs/registry/features/*.json`, `CLAUDE.md`

##### Task 5.2a: Registry + docs (S)

#### Story 5.3: Device checklist run (wall-clock blocker: owner + real phone)
**As the** operator, **I want** a written iOS Safari + Android Chrome checklist executed, **so that** viewport/keyboard behavior is verified on real devices (Playwright/CDP cannot emulate it).
**Acceptance Criteria**:
- Checklist covers URL-bar collapse, keyboard open/close, rotation, tap-to-keyboard after scroll, safe-area overlap, no unexpected keyboard on auto-advance, thumb reach of primary action.
  - *Given* the manual instance on a phone over LAN/Tailscale, *When* each item is executed, *Then* pass/fail and a screenshot are recorded in `design/device-checklist.md`.
**Files**: `project_plans/review-queue-revamp/design/device-checklist.md` (new)

##### Task 5.3s: Early device smoke right after Story 4.4 (3 checks: URL-bar collapse, keyboard open on the terminal, primary action reachable) on the manual instance over Tailscale, owner + phone (XS agent, wall-clock owner); catches viewport assumptions before 4.5-4.7 build on them. 5.3 stays the full run.
##### Task 5.3a: Write the checklist (XS)
##### Task 5.3b: [BLOCKER: owner + device] Execute and record (XS agent, wall-clock owner)

#### Story 5.4: Dashboard panel for before/after
**As the** operator, **I want** a before/after panel, **so that** the p50/p95 improvement is visible per `select_ready_*` stage.
**Acceptance Criteria**:
- `ssq-terminal-experience` dashboard gets p50/p95 per `select_ready_cold`, `select_ready_snapshot`, `select_ready_warm` and per split stage (`select_to_mount`, `mount_to_connect`, `connect_to_first_data`, `first_data_to_paint`). There is no gauge and no layout-flag panel: layout before/after and `warm_set_size` come from the committed harness files (`scripts/review-queue-latency-check.ts` output) and the console debug hook.
  - *Given* samples from Story 1.3 and after, *When* the dashboard loads, *Then* the seven stage series render and the PromQL is recorded and verified against live VictoriaMetrics output.
**Depends on**: Story 1.1s and 1.1 (the `select_ready_*` stages exist). **Files**: dashboard JSON under the repo's observability dashboards directory (path found by Task 5.4a), `docs/how-to/find-terminal-input-lag.md`

##### Task 5.4a: Locate dashboard source, add panels, verify queries (S)

#### Story 5.5: Soak, flag flips and outcome record (wall-clock blocker: owner)
**As the** owner, **I want** to enable flags progressively and record outcomes, **so that** defaults flip only on evidence.
**Acceptance Criteria**:
- Order: `review_queue_snapshot_first` -> `terminal_ws_pool` (per 3.6) -> `review_queue_prefetch` -> `review_queue_dense_layout`; each after a soak window with `select_ready_*` and echo p95 compared to baseline.
  - *Given* each flip, *When* the soak window closes, *Then* a note records p50/p95 before/after and the decision to keep or roll back.
- Success metrics evaluated by re-running the committed Story 1.3 harness (`scripts/review-queue-latency-check.ts`) with the same seed and viewports, after reloading every client tab at each flip (flags apply on next page load and are cached in `localStorage`): next-item p50 < 300 ms and p95 < 1 s (or the finalized targets), mobile chrome <= 25%, existing behaviors unregressed.
  - *Given* final data, *When* evaluated, *Then* each requirements metric is marked met/not met with evidence links.
**Files**: `project_plans/review-queue-revamp/implementation/outcome.md` (new)

##### Task 5.5a: Prepare flip checklist and outcome template (XS)
##### Task 5.5b: [BLOCKER: owner + soak window] Flip flags and record outcomes (XS agent, wall-clock owner)

---

## Effort estimate

Basis: bands and weights INFERRED (ESTIMATION.md); recalibrate after the first implementer run. Raw tokens per task use class midpoints (XS 20k, S 55k, M 130k). Assumed mix: implementation runs ~12% output, rest mostly cached input after the first read, which makes CU roughly equal to raw tokens (in + 1.25cw + 0.1cr + 5out with 12% output and ~60% of input cached ~ 1.0 x raw). Design/mockup tasks are output-heavy (~25% output), so CU is ~1.5 x raw for those; applied below.

| Story | Tasks | Class mix | Raw tokens | Output share | Est. CU (before x1.75) | Wall-clock blocker |
|---|---|---|---|---|---|---|
| 1.1s Go stage enums | 2 | S+XS | 75k | 12% | 75k | none |
| 1.1 Metric | 4 | 3S+1XS | 185k | 12% | 185k | none (needs 1.1s) |
| 1.2 Facts spike | 1 | S | 55k | 8% | 55k | none |
| 1.3 Baseline (+ committed harness) | 2 | M+S | 240k | 10% | 240k | none |
| 2.1 Measure/audit | 3 | 2S+XS | 130k | 10% | 130k | none |
| 2.2 R1 | 3 | M+S+XS | 205k | 25% | 310k | owner pick |
| 2.3 R2 | 3 | M+S+XS | 205k | 25% | 310k | owner pick |
| 2.4 R3 | 3 | M+S+XS | 205k | 25% | 310k | owner pick |
| 2.5 R4 | 3 | M+S+XS | 205k | 25% | 310k | owner sign-off |
| 3.0 Snapshot-source spike | 1 | S | 55k | 8% | 55k | none |
| 3.1 Snapshot-first | 3 | S+M+S | 240k | 12% | 240k | none |
| 3.2 Lazy tab | 3 | S+M+S | 240k | 12% | 240k | R3 pick |
| 3.3 Remount audit | 2 | 2M | 260k | 10% | 260k | none |
| 3.4 Prewarm+prefetch (Terminal-only) | 6 | 3M+S+2XS+S | 520k | 12% | 520k | none |
| 3.G Prewarm go/no-go gate | 1 | XS | 20k | 8% | 20k | none |
| 3.4x Stream registry (cond., draft) | 5 | S+4M | 575k | 12% | 575k | 3.G NO-GO / 3.4e data |
| 3.5 Visibility gate | 3 | M+2S | 240k | 12% | 240k | none |
| 3.6 WS pool eval | 1 | M | 130k | 10% | 130k | none |
| 3.7 Server prewarm (cond., draft) | 4 | 2M+2S | 370k | 12% | 370k | 3.G NO-GO / 3.4e data |
| 4.1 Flags | 2 | 2S | 110k | 12% | 110k | none |
| 4.2 AskSnippet (cond.) | 3 | S+M+XS | 205k | 12% | 205k | none |
| 4.3 Seam (+filter sheet 4.3f, status slot 4.3g) | 7 | 4S+3M | 495k | 12% | 495k | R1+R2 picks |
| 4.4 Viewport/header (+4.4e smoke gate) | 5 | 4S+XS | 240k | 12% | 240k | R1 pick; 5.3s device smoke |
| 4.5 Row content (+4.5d gating/feedback, 4.5e skip/undo) | 5 | 4S+M | 350k | 12% | 350k | R2 pick |
| 4.6 A11y/roving (+4.6e sequence, 4.6f help/keys) | 6 | XS+M+4S | 370k | 12% | 370k | none |
| 4.7 Detail header (+4.7d action tray) | 4 | 3M+S | 445k | 12% | 445k | R3 pick |
| 4.8 History (optional polish, cond.) | 1 | S | 55k | 12% | 55k | R3 pick |
| 4.9 AskPanel | 3 | M+2S | 240k | 12% | 240k | R3 pick |
| 5.1 Tests/gates (+5.1c flag matrix) | 3 | M+2S | 240k | 10% | 240k | none |
| 5.2 Docs/registry | 1 | S | 55k | 15% | 55k | none |
| 5.3 Device checklist (+5.3s early smoke) | 3 | 3 XS | 60k | 10% | 60k | owner + device |
| 5.4 Dashboard | 1 | S | 55k | 10% | 55k | none |
| 5.5 Soak/outcome | 2 | 2 XS | 40k | 10% | 40k | owner + soak |

Sum of the CU column (recounted by script after repair iteration 2) is about 6.96M; it includes conditional Stories 3.7 (draft 370k), 4.2 and 4.8 and excludes conditional 3.4x (draft 575k). Repair iteration 2 added Story 3.G (20k), Story 4.9 (240k), tasks 4.3f/4.3g/4.4e/4.5d/4.5e/4.6e/4.6f/4.7d/5.1c/5.3s, and replaced the 3.4x and 3.7 placeholders with draft sizing.

- **Verification multiplier**: x1.75 (spec-compliance + code-quality review per story, `6-verify` layers, CI reruns) gives roughly **12.2M CU** (13.2M if 3.4x runs), size band **Large (3-15M)**, informational. Planning overhead already spent is excluded.
- **Critical path in agent waves**:
  - Wave 1 (parallel): Story 1.1s (Go), Story 1.2, Story 2.1, Story 3.0, Story 4.1; Story 1.1 follows 1.1s (same wave if sequenced).
  - Wave 2: Story 1.3 (needs 1.1 and 1.1s merged and a manual instance); R1 mockups (needs 2.1) in parallel.
  - Wave 3 (parallel after 1.3): Story 3.G (gate; first), then 3.1 (needs 3.0, 4.1), 3.3; R1 -> R2 -> R3 -> R4 serialize on owner picks. On 3.G NO-GO the 3.4x ADR and 3.7 design note move to the front of this wave and 3.4 drops to a small follow-up.
  - Wave 4: Stories 3.4 (needs 3.G GO, 3.0, 3.1, 3.3 verdict; ends with Task 3.4e re-measure), 3.5, 3.6 in parallel (3.4 and 3.5 share `TerminalPool.tsx`, so sequence 3.4 then 3.5, or one worktree each with a merge order), 4.3 skeletons (needs R1+R2).
  - Wave 5 (parallel): 4.4 (then the Task 5.3s device smoke), then 4.5, 4.6 (separate files), 3.2, 4.7 and 4.9 after R3; conditional 3.7, 4.2, 4.8 run only if triggered.
  - Wave 6: 5.1, 5.2, 5.4, then wall-clock blockers.
  - Serialization points on shared files: `page.tsx` (1.1b, 3.2a, 3.4d, 4.3d, 4.4, 4.6, 4.7, 4.8: one worktree/merge order, call-site-only diffs), `SessionDetailView.tsx` (3.2, 4.7, 4.9: in that order), `TerminalPool.tsx` (3.G-demoted 3.4, 3.5), `TerminalOutput.tsx` (1.1c, 3.1c, then 3.2b if needed, in that order), `feature_flag_specs.go` and `reviewQueueFlags.ts` (4.1 only).
  - Worker briefing: separate worktrees per parallel worker; check `df` and `free -g` before waves; no unscoped `pkill`.
- **Overrun checkpoint**: pause and report the delta if spend is > 25% over the table value for the stories completed (informational, not a cut request). Per-story trigger examples: Story 3.4 above 556k CU; Story 1.3 above 231k CU; Story 3.4x above 720k CU.
- **Wall-clock blockers (the real calendar)**:
  1. Owner picks after each design round R1-R4 (owner). Longest chain: R1 -> R2 -> R3 -> R4, each gating Epic 3.2/4.x work.
  2. Manual instance availability and real-device run for Story 5.3 (owner + phone).
  3. Soak windows per flag flip in Story 5.5 (owner; window length chosen by owner after seeing metric volume).
  4. CI queue and review latency on the PR(s) (make-only CI can be long; batch fixes).
  5. Owner decision on conditional stories 3.7, 4.2, 4.8 only if audits trigger them.

---

## Review dispositions (repair iteration 1)

Source: `architecture-review.md` (AR) and `adversarial-review.md` (ADV). F = fixed in this plan; A = accepted with reason.

| Finding | Disposition |
|---|---|
| AR blocker: no owner for a prefetched stream | F: prefetch descoped to Terminal-only warming, `warm_hit` redefined, Task 3.4-0, fallback Story 3.4x (ADR-040 decision 2) |
| ADV blocker: metrics cannot pass the beacon enums | F: Story 1.1s (Go enums + whitelist + tests); encoding by fixed stage enum, labels dropped (Observability Plan) |
| AR/ADV: three flags vs "two"/"own switch" | F: Pattern table, Risk Control, Story 3.2 (gated by dense flag) |
| AR/ADV: flag registration in 3.1a and 4.1 | F: 3.1a removed; 4.1 is the only editor |
| AR: `maxStreams` pressure signal | F: signal redefined (pool occupancy, saveData, hidden) in 3.4 |
| AR: compact header wrapper override | F: superseded 2026-12-17: compaction at all widths, Header not mounted (Story 4.4, ADR-041 amended) |
| AR: `TerminalOutput.tsx` / `page.tsx` growth | F: line budgets and file order (Tech Debt, 4.3, 5.1) |
| AR: 3.4 and 3.5 both rewrite the pool | F: policy in `warmPolicy.ts`; 3.5 flag-off keeps per-terminal path |
| AR: typestate and `StaleFrame`/`SessionId` types | F: typestate recorder (1.1a), `StaleFrame` union (3.1), branded `SessionId` (3.4) |
| AR: parse flags at the boundary | F: `resolveReviewQueueFlags` (4.1) |
| AR/ADV: 3.7 trigger circular | F: provisional at 1.3, final at Task 3.4e |
| AR: 4.2 redaction module and layer | F: `secretscan` in service layer |
| AR: 4.8 vs 3.4 interplay | F: explicit settled event; 3.4 tests rerun under 4.8 |
| ADV: snapshot-first hook mismatch (20 vs 40 lines, redaction) | F: Story 3.0 spike; cold placeholder only on existing cache entry |
| ADV: 3.4 understates change; make 3.3 hard prerequisite | F: scope decision makes the work Terminal-only; 3.4 hard-depends on 3.3's verdict (not on the 25% change) |
| ADV: flag semantics vs rollback/soak | F: Risk Control, 3.6, 5.5 |
| ADV: owner non-response | F: stop rule in Epic 2 |
| ADV: prefetch failure modes | F: ACs and `failed` outcome in 3.4 |
| ADV: reproducible latency harness | F: committed `scripts/review-queue-latency-check.ts` in 1.3, reused by 5.5 |
| AR nitpicks (glossary name, effort-row text, "byte-identical", Fowler/PoEAA wording, findings committed) | F: renamed `QueueModeFrame`, 3.1 AC wording, pool wording, 5.2 commit note; 4.3 class mix corrected to 3S+2M in the table |
| ADV minor: ports 62871/62872 free before Story 2.1 | A: covered by the CLAUDE.md recipe cited in Story 1.3a; implementers must run `ss -ltnp` first |
| ADV minor: docs-coverage accepts the CLAUDE.md index row | A: Story 5.2 AC already runs `make docs-coverage` |
| ADV: latency targets only evaluated by the owner | A: latency is flaky in CI by repo rule (no wall-clock assertions); the harness makes the manual check reproducible |
| AR: "Ready for implementation" with open design questions | A: owner picks are named blockers with the stop rule; Epic 3 work that does not depend on R3 proceeds |

## Review dispositions (repair iteration 2)

Source: `pre-mortem.md` (PM), the consistency review (B/C/N items) and the architecture/adversarial nits.

| Finding | Disposition |
|---|---|
| PM P1 #1: Terminal-only prewarm may not reach p50 < 300 ms | F: Story 3.G go/no-go gate between 1.3 and 3.4 with a stated ceiling formula and ghostty rule; NO-GO re-orders Epic 3 to the 3.4x ADR and 3.7 design; draft sizing for 3.4x (575k) and 3.7 (370k) in the effort table; Epic 3 goal states the metric may be met only by 3.4x or 3.7 |
| PM P1 #2: stale guard gated by one flag | F: guard is a property of every `PrewarmedEntry`/snapshot-painted Terminal in `TerminalPool` (Story 3.1, 3.4, Glossary, Pattern table); `prefetchCap` is 0 unless `snapshotFirst` (Risk Control, 3.4, 4.1 note); 8-combination matrix test in Story 5.1 (Task 5.1c) |
| PM P2/P3 (#3-#7) | F: Pre-mortem mitigations table, stop-rule rework limit, Story 1.3 quantified baseline, Task 5.3s/4.4e early device smoke, `data-session-id` + token tests |
| B1: Story 5.4 metric shape; ux.md N1 encoding | F: 5.4 reworded to `select_ready_*` p50/p95 per stage plus the four splits, no gauge/layout split; ux.md N1 rewritten to the stage enum |
| C3: one metric naming | F: `select_ready_*` stages; `SelectToReady` is the recorder name (Glossary naming rule, 1.1, 3.1, 3.2, 3.6, 5.4, 5.5) |
| B2: ask panel coupled to DefaultTab | F: Story 4.9 AskPanel (independent of `DefaultTab`); Story 3.2 keeps only the default-tab choice; waves, effort and validation updated |
| C1/C2/C4/N4 | F: `requirements.md` scope note (conditional backend work, desktop compaction scope, three-flag rationale); Story 4.8 marked optional polish |
| N1: UX flows without stories | F: tasks with file lists under Epic 4: 4.3f filter sheet, 4.3g status slot, 4.5d offline/stale gating + toasts, 4.5e skip/undo, 4.6e owner-action/plan-review in the j/k sequence, 4.6f shortcut help + `a`/`d`/`s`/`z`, 4.7d mobile action tray |
| N2/N3: Files lists and `page.tsx` wave list | F: 3.4 no longer lists `reviewQueueFlags.ts`; serialization list now includes 4.3d and `SessionDetailView.tsx`; `TerminalOutput.tsx` sequence qualified |
| Architecture nit: breakpoint citation | F: Header hides below 900 px at `Header.css.ts:28`; `globals.css:177-181` is a separate 1024px `--header-height` override (Unresolved Questions, Story 4.4); desktop-wide treatment retained; superseded by the 2026-12-17 ADR-041 amendment |
| Architecture nit: `warmRef` classification | F: checklist line in Task 3.4-0 |
| Adversarial nits: Story 1.1 ACs, `terminalLatency.test.ts` | F: ACs reworded to `select_ready_*` beacons; test file added to Story 1.1 Files |
