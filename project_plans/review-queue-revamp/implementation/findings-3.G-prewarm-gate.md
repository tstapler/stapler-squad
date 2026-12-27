# Findings 3.G and 3.0: prewarm gate verdict, re-ordered Epic 3, snapshot-source spike

Date 2026-12-17. VERIFIED = command run or file opened; INFERRED = reasoned. Inputs: `findings-1.3-baseline.md` sections 2, 5, 6; `findings-1.2.md`.

## Story 3.G verdict

| slice | cold p50 | ceiling gain (select_to_mount + terminal_create build) | predicted warm p50 | rule |
|---|---|---|---|---|
| steady state (revisit) | 128 ms desktop, 148 ms mobile | 9 to 10 ms | 119 / 138 ms | GO, but vacuous: target already met, gain about 10 ms |
| first select of a session | 417 ms desktop, 331 ms mobile (p95 1177 / 1264) | same 9 to 10 ms | 408 / 321 ms | NO-GO: the cost is `connect_to_first_data` (about 208 ms), which Terminal-only prewarm cannot touch |

Ghostty shares `TerminalPool` (findings-1.2 fact 2), so the arithmetic alone decides. Verdict: **GO on the rule as written, vacuous; NO-GO for the first-select slice.** Terminal-only prewarm (Story 3.4, `PrewarmedEntry`) is not built: its predicted gain (about 10 ms, at most 98 ms if the ghostty WASM load were not already hoisted into the pool, which it is: `TerminalPool.tsx` preloads and `loadGhostty()`s at provider mount) does not justify a stale-frame guard surface.

## Re-ordered Epic 3

1. 3.G, 3.0 (this note) done.
2. Server-side first-attach cost (ADR-042, supersedes the 3.7 hub warm-hold and the 3.4x adopt design): built as hub prewarm plus `StreamWarmer` plus `useReviewQueuePrefetch`.
3. Runtime warm-up at queue idle (chunks), part of the same hook.
4. 3.3 remount audit: closed, key stays (`select_to_mount` 6 to 9 ms is under 5% of cold).
5. 3.1 snapshot-first, 3.4 `TerminalPool.prewarm`, 3.5 central visibility listener: not built (3.1 and 3.4 are hard-gated by 3.0 below; 3.5 only matters with N warm Terminals, which there are none).
6. 3.2 lazy default tab: unblocked by R3 (provisional), separate follow-up after this work.
7. 3.6: report only (`findings-3.6-ws-pool.md`).

Measured reason the order changed (walk harness, `findings-3.7-latency-results.md`): the first attach of a hub costs about 300 ms more than a re-attach because `renegotiateLocked` sees a size change and `applyNegotiatedSize` pays the forced-redraw resize plus the 200 ms quiet period; the hub (and its `negotiatedSize`) is never deleted from `hubRegistry` (`connectrpc_websocket.go:608`, no `Delete` anywhere), so later attaches at the same size skip it. That corrects findings-1.3's "first select per page load": the slow slice is first attach per server life or size change, and the page-load slice is a separate roughly 1 s client cost (chunks, first Terminal, first socket).

## Story 3.0 snapshot-source spike (only what 3.1 and 3.4 would need)

- (a) Redaction: none on this path. `useTerminalSnapshot.ts` has none; the server handler `server/services/sessionstream/terminal_service.go:80` returns `inst.Preview()` trimmed to the last N lines with no `secretscan`/redact call (grep for `redact|Redact|secretscan` in that file is empty). The plan's rule: no redaction owner means 3.1 and 3.4 do not render snapshot content. VERIFIED by reading.
- (b) Line count: `LAST_N_LINES = 20`, 5 s cache with 20% jitter (`useTerminalSnapshot.ts:18-22`). VERIFIED.
- (c) Cache hit rate on a queue-card selection: not measured; no consumer is built on it.
- (d) Geometry: the source is plain preview text with no cols/rows, so it cannot be written as a full-pane snapshot into an xterm of the live size; a faithful placeholder would need the stream's own first snapshot. VERIFIED by reading.
- Consequence: of {hook as-is, geometry snapshot RPC, no cold placeholder}, this work uses **no cold placeholder**. `review_queue_snapshot_first` stays registered, default off, with no behavior behind it.
