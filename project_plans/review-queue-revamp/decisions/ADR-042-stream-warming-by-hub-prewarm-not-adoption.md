# ADR-042: Warm neighbours by prewarming the server hub, not by adopting a prefetched stream

**Status**: Proposed (project-local; refines ADR-040 decisions 2 and 3; plan Story 3.4x)
**Date**: 2026-12-17
**Project**: review-queue-revamp

## Context
Story 3.G ruled GO for Terminal-only prewarm but showed it removes only 9 to 10 ms of a 128 to 148 ms steady-state select and nothing of the slow cases (`findings-3.G-prewarm-gate.md`). Those cases, re-measured in `findings-3.7-latency-results.md`, are:

1. The first select after page load (about 1 s): the lazy `SessionDetailView` and `TerminalOutput` chunks, the first Terminal and the first WebSocket. Not neighbour-specific.
2. The first attach of a session's hub (about 300 ms more than a re-attach): `StreamHub.renegotiateLocked` sees a changed size, so `applyNegotiatedSize` runs the forced-redraw resize plus the 200 ms quiescence quiet period (`session/streamhub/hub.go:1012`, `quiescence.go:19`). The hub object and its `negotiatedSize` outlive teardown (`hubRegistry` keeps the hub; `session/streamhub/resize.go:99-124` skips the resize when the size is unchanged), so this is paid once per session per server life, and again whenever the viewport size changes. In a review queue that is most items, since the operator has not looked at them yet.

The plan's fallback for case 2 was Story 3.4x, a `WarmStreamRegistry` that holds a prefetched stream and lets `useTerminalStream` adopt it. Adoption must move connection ownership out of `useTerminalStream` (965 lines, generation fences, flow control, resync gate) and `TerminalOutput` (about 2500 lines), the refactor `TerminalPool.tsx:20-37` judged too risky, and it still needs the first-paint and stale-frame guards of ADR-040 for a stream whose output nobody is showing.

## Decision
1. **Warm the server, not the client.** Add `CurrentPaneRequest.prewarm` (`proto/session/v1/events.proto`, field 8). A stream opened with it makes the server size the session's hub for `target_cols x target_rows` through the normal vote path (a throwaway resize-capable subscriber), then ends. It sends no output, so no Terminal, pool entry, snapshot or input path is involved, and ADR-040's stale/read-only guard has nothing to guard: this change creates no `PrewarmedEntry` and renders no snapshot.
2. **A prewarm changes no session state.** It is handled in `streamTerminal` before `AcquireTerminalView` and the hibernation resume. It does not stamp last-viewed (which feeds review state, `session/domain/review_state.go`), does not note an operator open, and does not restore, start or resume anything (it does start a refcounted control-mode client for the warm only, undone by the deferred `StopControlMode`): a session that is hibernated, not started, backend-dead, read-only (blocked, so it casts no vote), external, a shell stream, or not on the hub path is skipped silently. The review gate and detection code are untouched.
3. **A non-React `StreamWarmer` owns the client side** (`web-app/src/lib/terminal/StreamWarmer.ts`): one warm at a time, aborted when its item leaves the wanted set, 4 s ceiling, a 10 minute freshness ledger keyed by session and size (the hub keeps its size, so repeats are waste), skipped for `document.hidden` and `saveData`. `warmPolicy.computeWarmSet` picks next `cap` (2, or 1 without `terminal_ws_pool`) plus previous 1, so the bound stays 3 as in ADR-040. `useReviewQueuePrefetch` starts warming only after the open item's first paint (`selectToReady.onReady`, an explicit event, not a timer) and cancels on any selection change. With nothing open it warms the queue head, which also fetches the detail-view chunks (`runtimeWarmup`) at idle.
4. **Size comes from the last real handshake** (`rememberHandshakeSize`). With none yet (first select of the page) only the chunks are warmed.
5. **Flag.** `review_queue_prefetch` gates all of it; `prefetchCap` no longer depends on `review_queue_snapshot_first`, since nothing is rendered (ADR-040 decision 3's coupling existed because the warm was a snapshot frame). `review_queue_snapshot_first` stays registered and unused. Defaults are unchanged (off); off is the exact current path because every new call is behind `cap > 0` and the proto field defaults false.

## Alternatives rejected
- **`WarmStreamRegistry` adopt/release (plan 3.4x)**: highest possible gain (also hides the 100 ms connect and first-data), but needs the `useTerminalStream` ownership refactor and a guard for an unattended live stream. Revisit only if a measured p50 target stays unmet after this change.
- **Shortening the 200 ms quiet period for first-paint-only attaches**: the quiet wait lets a TUI finish redrawing before the first-paint capture; a capture taken mid-redraw followed by relative-cursor redraw frames risks garbled output. Not verifiable with the seeded plain-text panes, so not changed.
- **Hub warm-hold beyond the 5 s grace (plan 3.7)**: unnecessary, since the negotiated size already survives teardown; the baseline's hub-warm cell showed no gain from a live hub.
- **Probing with a real attach**: it would stamp last-viewed and note an operator open, changing review state for items the operator has not opened.

## Consequences
- One short extra stream per warm target; echo p95 and the `[prewarm]` server log line (`took_ms`) are the regression signals. The attach limiter is bypassed, bounded by the one-at-a-time client rule.
- A neighbour whose real handshake size differs from the last one (phone versus desktop, a resized window) is warmed for the wrong size and pays the resize at attach, as today.
- Hubs are never kept warm by this change; only the persisted size is used.
- Flags apply on next page load, as for the other review-queue flags.
