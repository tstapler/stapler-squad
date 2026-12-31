# Use review-queue prefetch

`review_queue_prefetch` makes the next review-queue items open faster by sizing their server-side stream hubs before you step to them. It is off by default.

## What it does

- Once the open item's terminal has painted, it warms the next two items and the previous one (the next one only when `terminal_ws_pool` is off). With no item open it warms the head of the queue and fetches the detail-view code at idle.
- A warm is a short stream (`CurrentPaneRequest.prewarm`) that makes the server resize the neighbour's pane for your current terminal size and wait out the redraw. Your later attach finds the size already set and skips that wait (about 200 ms).
- The server checks `review_queue_prefetch` itself: with it off, a prewarm stream is refused at once, whatever the client sends. Only one warm per session runs at a time, at most two run server-wide, and a real attach to a session cancels its running warm so it never waits on one.
- A warm sends no output and changes no review state: it does not stamp last-viewed, and it never restores, starts or resumes a session. Read-only, hibernated, stopped and external sessions are skipped.
- It is skipped in a hidden tab and under `saveData`. Any selection change cancels in-flight warms.

## Turn it on

Settings, Features, `review_queue_prefetch`. The client reads it on the next page load; the server reads it on every prewarm. It does not need `review_queue_snapshot_first`, which is now a no-op. `terminal_ws_pool` on is recommended (cap 2 instead of 1).

## Check it

- Browser console: `[prewarm] session=<id> outcome=warmed|cancelled|failed|skipped_hidden`.
- Server log: `[prewarm] hub sized ahead of attach ... took_ms=`.
- `bun scripts/review-queue-latency-check.ts walk` against a manual instance compares step latency with the flag on and off (see the header of that script).

## Limits

A neighbour attached later at a different terminal size (another device, a resized window) pays the resize as before. The first select of a page load is not helped by neighbour warming, only by the idle chunk fetch.
