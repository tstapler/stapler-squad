# ADR-040: Three live flags and a bounded, centrally owned prefetch warm set

**Status**: Proposed (project-local; next number after `docs/adr/ADR-039`)
**Date**: 2026-12-16
**Project**: review-queue-revamp

> **Amended by ADR-042 (2026-12-17):** decisions 2 and 3's Terminal-only warm and the rule that `prefetchCap` is 0 unless `review_queue_snapshot_first` is on no longer hold. The warm is a server hub prewarm that renders nothing, so `review_queue_prefetch` alone sets `prefetchCap` (2 with `terminal_ws_pool`, else 1) and `review_queue_snapshot_first` is a registered no-op. The server also refuses prewarm streams while `review_queue_prefetch` is off.

## Context
Selecting a queue item remounts `SessionDetail` (`web-app/src/app/review-queue/page.tsx:403`, `key={selectedSession.id}`) and opens a terminal stream per selection. `TerminalPool` caches Terminals across selections (LRU 8) but deliberately not the stream (`web-app/src/lib/terminal/TerminalPool.tsx:20-37`). Prefetching multiplies WebSocket streams, server hubs and forced-redraw resizes (research/pitfalls.md A1-A6). The requirements ask for separate live-settable flags for layout and prefetch and an exact legacy off path.

## Decision
1. Ship three independent flags in `server/services/flagsvc/feature_flag_specs.go`, all default off and live-settable (no env vars): `review_queue_snapshot_first`, `review_queue_prefetch`, `review_queue_dense_layout`. Instrumentation (`select_to_ready`) is ungated.
2. Prefetch is client-side first and **Terminal-only**: a thin policy hook `useReviewQueuePrefetch` over a new `TerminalPool.prewarm()` that creates the pooled xterm Terminal and writes one snapshot frame. No stream is prefetched, because no module can own one: `TerminalPool` deliberately owns only the Terminal (`web-app/src/lib/terminal/TerminalPool.tsx:20-37`), the stream lives in `useTerminalStream` inside the mounted `TerminalOutput`, and `page.tsx:403` (`key={selectedSession.id}`) remounts that subtree on every selection. The pool, not callers, enforces the bound: `WarmSet` = next 1-2 plus prev 1 (cap 3), inside `maxSize` 8, with a `PrewarmedEntry` protection class (policy in `warmPolicy.ts`) so a prewarmed entry is not evicted before use. `warm_hit` means a docked `PrewarmedEntry`. The live stream still attaches at mount. Fallback if Story 3.4e data shows Terminal-only warming misses the target: a non-React `WarmStreamRegistry` (`adopt`/`release`, called from `useTerminalStream`), under its own ADR, hard-dependent on Story 3.3's `key=` verdict.
3. Prefetch starts only after the current terminal is ready, is computed after auto-advance settles (avoiding the documented double-advance window), is cancelled on rapid j/k, and is skipped when `document.hidden`, `saveData`, or the pool is at >= 6 of 8 non-warm entries (the mux `maxStreams` is not a pool quantity). With `terminal_ws_pool` off, N is capped at 1, encoded once in `resolveReviewQueueFlags`, which also forces `prefetchCap` to 0 unless `review_queue_snapshot_first` is on. The stale/read-only guard is a property of every `PrewarmedEntry` and snapshot-painted Terminal in `TerminalPool`, independent of any flag, so no one of the eight flag states exposes an input-accepting stale Terminal (pre-mortem P1 #2).
4. Hidden warm terminals are never `display:none`, never send a backend resize for a non-active session, and snapshot writes carry a request token so a late response never reaches another session or overwrites live content.
5. Server-side prewarm (hub warm-hold) is conditional: built only if the baseline shows server-attributable stages dominate after client steps are measured.

## Alternatives rejected
- **One combined flag**: cannot roll back latency and layout independently; contradicts requirements.
- **New LRU library / from-scratch pool**: loses pin/dock/keepalive semantics already tested in `TerminalPool` (build-vs-buy.md).
- **Keep N views mounted and hidden** (architecture option C): WebGL context cap (~16), restructures the `key=` boundary, higher risk than pool-based warm.
- **Server prewarm first**: backend hub-lifecycle change with no measurement showing it dominates.

## Consequences
- Off paths are byte-identical, so rollback is a flag flip.
- Cap logic lives in one module and is unit-testable with fake timers.
- Prefetch value depends on `terminal_ws_pool`; Story 3.6 evaluates and the owner flips it.
- Terminal-only warming hides Terminal creation and gives content at mount but not connect-to-first-data time; that residual is what the Story 3.4e re-measure decides on (server prewarm 3.7 or registry 3.4x).
- Metrics use a fixed stage-enum encoding (Story 1.1s) rather than new labels.
- Flags apply on the next page load and are cached in `localStorage`; rollback and soak notes say so.
- Prewarm adds one snapshot fetch per `WarmTarget`; the echo p95 alert and the `prewarm_outcome` debug counter guard regressions.
