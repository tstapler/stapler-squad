# Findings 3.6: `terminal_ws_pool` evaluation (report only)

Date 2026-12-17. VERIFIED = measured by the commands named. Harness: `scripts/review-queue-latency-check.ts walk` (12 seeded sessions, one page load, `Next` through all with a 2.5 s dwell, 1 walk per cell), fresh server process per cell (hubs start unsized), manual instance `:62873`, `review_queue_prefetch=off` in every cell. Host load average 1 to 6. Summaries: `latency/{Z-off,P-pool-only,P-renderer-only,P-both-off,P-both-on}/walk-summary.json`.

## Desktop 1440x900, p50 / p95 in ms (n = 11 steps, 1 click)

| cell | pool | ghostty | step p50 / p95 | `mount_to_connect` (step) | `connect_to_first_data` (step) | `first_data_to_paint` (step) | first click |
|---|---|---|---|---|---|---|---|
| P-both-off | off | off | 515 / 562 | 195 | 208 | 101 | 1443 |
| P-pool-only | on | off | 517 / 562 | 205 | 207 | 98 | 1154 |
| P-renderer-only | off | on | 445 / 483 | 150 | 208 | 71 | 1054 |
| P-both-on (= Z-off) | on | on | 431 / 514 (430 / 493 on the repeat) | 144 | 205 | 75 | 1010 to 1025 |

Mobile 390x844 step p50: 370 (both off), 362 (pool only), 331 (renderer only), 331 (both on).

## Reading (INFERRED from the table; n is small)

- The renderer flag (`ghostty_renderer`) carries the step gain: about 70 ms desktop (515 to 445) and about 35 ms mobile, in `mount_to_connect` and `first_data_to_paint`. Turning the pool on with the renderer off changes nothing (517 vs 515).
- The pool alone does not move `connect_to_first_data` (about 207 ms in every cell): that stage is the server's first-attach resize on a fresh hub, which no client flag changes. Only prewarm does (299 vs 455 ms in `findings-3.7`, and 244 vs 430 ms again in the last run below).
- The first click of a page load is about 1.0 to 1.4 s everywhere; pool plus ghostty gives the lowest (1010 to 1054) and both off the highest (1443, one sample, so noisy).
- Verdict for the owner's decision: keep `terminal_ws_pool` as it is; this A/B shows no step-latency benefit from the pool in this harness (loopback, 12 sessions, one walk). Its purpose is socket count under many terminals, which this harness does not stress. Not a recommendation to flip anything.

## Caveats

- One walk per cell, one sample for the click: treat differences under about 40 ms as noise.
- Loopback, fake `claude` transcripts, headless Chrome: no real network cost, which is what the pool would save.
- The flag is read per new stream with a 30 s refresh; open terminals keep their old socket until reconnect; the three review-queue flags are cached in `localStorage` and apply next page load (`docs/how-to/tune-terminal-ws-pool.md`).
- All flag changes were made on the manual instance (`STAPLER_SQUAD_INSTANCE=rq-lat`), never the owner's.
