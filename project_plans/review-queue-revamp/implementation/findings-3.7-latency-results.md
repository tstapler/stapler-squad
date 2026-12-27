# Findings: neighbour prewarm latency results (Epic 3, ADR-042)

Date 2026-12-17. VERIFIED = measured by the commands named; INFERRED = reasoned. Harness: `scripts/review-queue-latency-check.ts walk` (new: one page load, open the queue head, `Next` through 12 seeded items with a 2.5 s dwell; each item is a first select of that page load). Manual instance on `:62873`, flags `terminal_ws_pool=on`, `ghostty_renderer=on` set live and read back by the harness, `review_queue_prefetch` toggled on the SAME binary. Desktop 1440x900, headless Chrome, loopback, fake `claude` transcripts (plain scrolling output, not a real TUI). Host load average 9 to 38 during runs (noisy). Raw data: `latency/<label>/walk-raw.json`.

## Headline

- With a FRESH server (hubs not yet attached) the first attach of each neighbour costs about 200 ms more: stepping p50 **455 ms off versus 299 ms on** (n = 22 per arm, 2 runs each, labels `F1`/`F2`), `connect_to_first_data` p50 205 versus 2 ms. VERIFIED (`latency/F{1,2}-{on,off}`, server log `[prewarm] ... took_ms=204` on the warms that paid the resize).
- It does not reach the steady-state re-select (about 100 ms): on-arm stepping is 250 to 300 ms because `mount_to_connect` (about 160 ms) and `first_data_to_paint` (about 100 ms) are client costs the warm does not touch. Terminal creation/adoption is not warmed (ADR-042 rejects it for now). VERIFIED.
- p95 is not improved reliably (off 496, on 575 in the pooled F runs; one on-run had two 575 and 636 ms outliers while the host was loaded). The p50 gain is the claim; the tail is unproven.
- The roughly 1 s first select of a page load (`walk_click`: off 1398/1037, on 1080/1050 ms) is not shown to improve: the difference is within run-to-run noise. The idle chunk warm-up is unproven. Page-load warming of the queue head also cannot send a size until one real attach has happened in the page (`rememberHandshakeSize`), which is why the first click still paid `connect_to_first_data` = 212 ms in F1-on.
- Steady state is unchanged, as expected: re-select p50 105 off versus 95 on (22 samples each, `W1`).

## Confounds found while measuring (so later readers do not repeat them)

1. Hubs live in `hubRegistry` for the process lifetime and keep `negotiatedSize` (`connectrpc_websocket.go:608`, no `Delete` anywhere), so any second run in the same server process attaches to already-sized hubs even after re-seeding sessions of the same name. The runs `W1`, `W2`, `W3`, `R1..R3`, `Q1..Q3` in `latency/` are therefore NOT fresh A/Bs: off and on look alike (about 250 ms) there. Only the `F` runs restart the server before each run (the `Q` script's restart silently failed: the new process lost the instance lock, so only `Q1-off` was fresh). Kept for the record, not used for the claim.
2. The first run after a server start reproduces the old baseline (`W0`, `W1-off`, `Q1-off`: 440 to 445 ms), matching findings-1.3's "first select" slice, which is really first attach per server life or per size change, not per page load.
3. `resetPaneSizes` (tmux `resize-window` to 80x24) does not re-trigger the resize cost: the hub compares against its own `negotiatedSize`, not the live pane size.

## Tables (VERIFIED, desktop, ms)

Fresh server, step selects (`walk_step`, 11 per run):

| arm | runs | n | p50 | p95 | connect_to_first_data p50 | mount_to_connect p50 | first_data_to_paint p50 |
|---|---|---|---|---|---|---|---|
| prefetch off | F1, F2 | 22 | 455 | 496 | 205 | 153 | 81 |
| prefetch on | F1, F2 | 22 | 299 | 575 | 2 | 165 | 97 |

Per-run step totals off: F1 466,410,469,436,455,442,458,462,556,470,450; F2 440,440,435,428,405,458,448,496,485,460,475. On: F1 299,575,403,452,258,310,381,388,448,636,378; F2 247,248,226,227,246,247,238,331,372,295,258.

Steady state (same server, hubs sized, `W1` walks 1 and 2): off p50 105 / p95 155, on p50 95 / p95 156 (n = 22 each).

Classes recorded: `cold` for every sample; no `snapshot_then_live` or `warm_hit` samples exist because no Terminal prewarm or snapshot-first is built (ADR-042). First-select slice of a page load: see headline.

## Not verified

- Mobile viewport was not run. Real TUI output, real network latency, and a phone-sized neighbour attach were not measured.
- The echo p95 alert and active-control-mode WARN rate were not compared with baseline (no soak).
- The shipped hook lazy-loads the warm stream module (`openLazily`) after the measured build; the logic is the same, re-measure at Story 5.5.
- n is small (two fresh runs per arm); treat 455 versus 299 as a clear direction, not a tight interval.

## Final-code re-measure (2026-12-17, commit with server flag gate and cancellation)

Same harness and instance as findings-3.6, fresh server per cell, pool on, ghostty on. Summaries: `latency/Z-on`, `latency/Z-off`. The server now refuses prewarm unless `review_queue_prefetch` is on, so `Z-on` also proves the server-side gate reads the live flag.

| desktop | step p50 / p95 | `connect_to_first_data` (step) | first click |
|---|---|---|---|
| prefetch off (Z-off) | 430 / 493 | 205 | 1025 |
| prefetch on (Z-on) | 244 / 297 | 2 | 1037 |

Mobile step p50: 331 off, 137 on (p95 431 vs 215). The first click of a page load is unchanged (about 1 s): neighbour warming cannot help the first select. n = 11 steps per cell, one walk. These runs predate the later review fixes (non-hub refusal, slot-before-probe, attach back-off), which do not touch the warm's timing path.
