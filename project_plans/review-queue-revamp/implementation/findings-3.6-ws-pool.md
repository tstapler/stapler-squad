# Findings 3.6: `terminal_ws_pool` evaluation (report only; not run in this pass)

Status: NOT RUN. The clean pool-only versus renderer-only A/B the plan asks for needs fresh-server runs per cell (see the confounds in `findings-3.7-latency-results.md`: a second run in one process attaches to already-sized hubs, which hides exactly the cost the pool flag changes). Four fresh-server cells (pool on/off x ghostty on/off), about 4 minutes each with the new `walk` command, were not run within this pass.

What is already known (VERIFIED in `findings-1.3-baseline.md`, with the flaw named there): pool plus ghostty on versus both off cut cold p50 from 418 to 128 ms (desktop). The two flags were flipped together, so the pool's own share is INFERRED (the +210 ms `connect_to_first_data` is server-side and a renderer flag cannot move it).

Caveats to record for the owner (from `docs/how-to/tune-terminal-ws-pool.md` and the plan): the flag is read per new stream with a 30 s refresh; open terminals keep their old socket until reconnect; the three review-queue flags are cached in `localStorage` and apply next page load. Prefetch cap is 2 with the pool on and 1 with it off (`resolveReviewQueueFlags`).

How to run it: for each cell, restart the manual instance, then `RQ_WALKS=1 bun scripts/review-queue-latency-check.ts walk --label P-<cell> --flags terminal_ws_pool=<on|off>,ghostty_renderer=<on|off>,review_queue_prefetch=off ...` and compare `walk_step` and `walk_click`. Enabling any flag on the owner's instance is the owner's action.
