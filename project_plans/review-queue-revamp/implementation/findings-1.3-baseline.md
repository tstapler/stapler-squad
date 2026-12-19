# Findings 1.3: Select-to-ready baseline and cold-time attribution

Story 1.3 of `plan.md`. Harness: `scripts/review-queue-latency-check.ts` (Bun + Playwright, run by hand, never CI, asserts nothing). Raw data and per-cell summaries: `baseline/A1`, `baseline/A2` (owner-live flags), `baseline/B1` (defaults). Labels: **VERIFIED** (command run or file opened, cited), **INFERRED** (reasoned, not directly measured).

## 0. Headline

1. **In this environment the cold select is already fast: p50 128 ms desktop, 148 ms mobile** (flags `terminal_ws_pool` + `ghostty_renderer` on, as on the owner's live instance). The plan's p50 < 300 ms target is met before any Epic 3 work. VERIFIED (`baseline/A1/summary.json`, `A2`).
2. The first select of each session per page load is much slower (desktop p50 417 ms, p95 1177 ms; mobile p50 331 ms, p95 1264 ms) and the extra time is server-side: `connect_to_first_data` of about 210 ms, which matches the hub's 200 ms resize quiet period. VERIFIED measurement; the code link is INFERRED (section 4).
3. With defaults (`terminal_ws_pool` off, `ghostty_renderer` off) every cold select costs about 210 ms more, again in `connect_to_first_data`: cold p50 418 / 388 ms. The two flags were flipped together, so mux and renderer effects are only partly separable (section 3). VERIFIED.
4. Run-to-run p50 CV between A1 and A2 is at most 8.8% for any cell and stage with p50 above 10 ms, and 0 to 1.1% for every total (section 2). The 25% bar is met.
5. Story 3.G: arithmetic says GO (predicted warm p50 about 119 ms desktop, 138 ms mobile), but the gain is only 9 to 10 ms, so it is a vacuous GO: the target is already met without prewarm. Section 6.

An earlier harness version with a helper tab open during phase 1 measured a bogus 2 s floor (about 2064 ms, quantized): background tabs in headless Chrome throttle `requestAnimationFrame`, and `useTerminalSizing.ts:152-170` waits on `setTimeout` plus two `requestAnimationFrame` calls before connecting. The harness now opens its helper page only for the hub-warm phase and calls `bringToFront()` before each selection. Those 2 s numbers are discarded and appear nowhere below. VERIFIED (log of the discarded run, `~/.stapler-squad/rq-A1-helper-artifact`, not committed).

## 1. Method and limits

- Build: this worktree, `make stapler-squad` (otelc build) succeeded in the fresh worktree, EXIT=0, twice (before and after the web changes). `make build` itself was not run. VERIFIED.
- Instance: manual, `PORT=62871`, `--remote-port 62872`, `STAPLER_SQUAD_INSTANCE=rq-baseline`, `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1`. The live `:8543` was never contacted (`refuseLive()` in the harness rejects 8543/8444). VERIFIED.
- Browser: Chrome 150 (puppeteer cache; Playwright's own Chromium install is incomplete on this host), headless, 1440x900 and 390x844 (DSF 2, touch). Host: 24 CPUs, load average 0.3 to 1.4 during A1 (`raw.json` `notes.load`). Earlier smoke runs at load 24 to 33 were not used.
- Seed: 12 sessions `rq-seed-01..12`, each running a fake `claude` that prints a deterministic Claude-Code-shaped ANSI transcript of 1552 tmux scrollback lines (`tmux capture-pane -S -` on 3 sessions, `raw.json` `tmuxScrollbackLinesSample`), then idles. VERIFIED.
- **Queue entry is an approval, not idleness.** Bash and fake-claude idle sessions never reached `GetReviewQueue` (the idle detector does not time out on static output), so each session gets an unmatched `PermissionRequest` hook (`POST /api/hooks/permission-request`, command `frobnicate --queue N`), re-posted every 150 s because the approval times out at 4 min (`server/services/approval_handler.go:140`). Items are `approval_pending`. The terminal-side path is identical; row content differs from idle items. LIMITATION.
- Not a real TUI: the transcript is plain scrolling output, not an alt-screen app. Real Claude Code redraws and large scrollback may change `first_data_to_paint`. LIMITATION.
- Toasts hidden by CSS (approval toasts covered the modal Close button). Onboarding modal pre-dismissed through localStorage. LIMITATION.
- Client flags `ghostty_renderer` and `mobile_input_layer` are read from localStorage before the server flag arrives (`flagStore.ts` `preloadFlagValue`, `TerminalPool.tsx:412-424`), so a fresh profile's first page load renders xterm with the pool path off regardless of server flags (seen on the first unprimed load: `renderer=xterm`). The harness loads once, then `reload()`s, then measures. INFERRED from those files plus the observation; worth a separate bug if first-load-after-flag-flip latency matters.
- Cells: viewport x warm class. `warm_hit` is always 0 (needs `prewarm`, not built). `snapshot_then_live` = re-select of the session just left (the pool entry is warm). `cold` = select of another session. `cold_hubwarm` = cold select while a second page holds a subscriber on that session's hub (hub already built, no teardown wait); it isolates hub warmth. Phase 1 alternates cold and snapshot clicks (every 4th is a modal Next-button step) until each cell has at least 60 samples; phase 2 does `cold_hubwarm` (30 samples). A hub is torn down 5 s after its last subscriber leaves (`session/streamhub/hub.go:46`, `DefaultHubTeardownGrace`), so "cold" revisits more than 5 s after leaving hit a cold hub; 36 of 48 desktop cold revisits waited over 6 s, and their stats match the all-revisits row. VERIFIED (`msSinceLastLeave` in `raw.json`).
- Beacon/console join: every `select_to_ready` console line was matched to its `cm.term_latency` beacon group (154/154 desktop, 154/154 mobile in A1). The tables use the console total and the beacon split stages. VERIFIED (`notes.beaconJoin`).
- Errors: A1 had 3 click timeouts (a row moved while the queue refreshed); each was skipped and logged in `notes.errors`. Counts per cell still reached 60 or more. VERIFIED.
- Single seeded sessions on one machine, local loopback: no network RTT. On a phone over Tailscale the connect and first-data legs grow. LIMITATION.

## 2. Baseline tables (ms, owner-live flags: `terminal_ws_pool` on, `ghostty_renderer` on)

Cell sizes: desktop cold 60, snapshot 64, hub-warm 30; mobile cold 61, snapshot 63, hub-warm 30 (A1; A2 within 1 of these). p50 / p95. Run A1; A2 is within the CV below.

| viewport | cell | n | total | select_to_mount | mount_to_connect | connect_to_first_data | first_data_to_paint |
|---|---|---|---|---|---|---|---|
| desktop | cold | 60 | 128 / 310 | 6 / 7 | 86 / 179 | 0 / 9 | 37 / 99 |
| desktop | snapshot_then_live | 64 | 62 / 118 | n/a | n/a | n/a | n/a |
| desktop | cold_hubwarm | 30 | 146 / 201 | 7 / 8 | 96 / 102 | 0 / 0 | 43 / 98 |
| mobile | cold | 61 | 148 / 415 | 6 / 8 | 130 / 178 | 0 / 212 | 17 / 23 |
| mobile | snapshot_then_live | 63 | 48 / 48 | n/a | n/a | n/a | n/a |
| mobile | cold_hubwarm | 30 | 164 / 165 | 6 / 8 | 138 / 145 | 0 / 0 | 17 / 26 |

The split stages are emitted only for cold selects (`selectToReady.ts`), so `snapshot_then_live` has a total only. VERIFIED.

Cold split by whether the session was seen since page load (A1 + A2 pooled, n = 120 desktop, 122 mobile):

| viewport | slice | n | total p50 / p95 | select_to_mount | mount_to_connect | connect_to_first_data | first_data_to_paint |
|---|---|---|---|---|---|---|---|
| desktop | first select of a session | 24 | 417 / 1177 | 7 | 165 | 208 | 75 |
| desktop | revisit (hub torn down) | 96 | 127 / 183 | 6 | 85 | 0 | 35 |
| mobile | first select of a session | 24 | 331 / 1264 | 7 | 95 | 212 | 20 |
| mobile | revisit (hub torn down) | 98 | 148 / 165 | 6 | 128 | 0 | 14 |

(stage columns are p50.) VERIFIED, computed from `baseline/A1/raw.json` and `A2/raw.json`.

The defaults run (B1: `terminal_ws_pool` off, `ghostty_renderer` off), n = 60 / 64 / 30 desktop and 61 / 62 / 30 mobile:

| viewport | cell | total p50 / p95 | mount_to_connect | connect_to_first_data | first_data_to_paint |
|---|---|---|---|---|---|
| desktop | cold | 418 / 484 | 123 | 209 | 85 |
| desktop | snapshot_then_live | 336 / 359 | n/a | n/a | n/a |
| desktop | cold_hubwarm | 444 / 512 | 145 | 204 | 93 |
| mobile | cold | 388 / 424 | 124 | 212 | 47 |
| mobile | snapshot_then_live | 265 / 289 | n/a | n/a | n/a |
| mobile | cold_hubwarm | 430 / 464 | 154 | 216 | 57 |

Console-only `terminal_create` mark (`[terminal_create]`, new, section 8): xterm `build_ms` p50 3 ms desktop, 2 to 3 ms mobile (B1); ghostty `build_ms` p50 3 ms desktop, 4 ms mobile, plus `load_ms` (the `loadGhostty()` wait) p50 48 ms desktop, 88 ms mobile (A1). VERIFIED.

**CV between runs A1 and A2** (`bun scripts/review-queue-latency-check.ts compare baseline/A1/summary.json baseline/A2/summary.json`, 2 runs, CV = (|a-b|/sqrt 2) / mean):

- All six totals: 0.0 to 1.1%.
- Every stage with p50 of 10 ms or more: 0.0 to 4.6%. The largest is mobile cold `first_data_to_paint` at 8.8% (p50 17 vs 15 ms).
- Bar of 25%: met. Two runs make a coarse CV estimate; I did not run a third. The runs shared one build, one instance and one machine state, so this shows harness repeatability, not between-machine variance. VERIFIED.

## 3. Ranked attribution of cold select time

Reading the tables. "Cold total" below is the steady-state revisit cold select (the common case in a click-through) unless noted.

| rank | candidate | cost (p50) | evidence | verdict |
|---|---|---|---|---|
| 1 | Terminal setup and connect path, client side (`mount_to_connect`: create, 50 ms layout-stability timer plus two rAF in `useTerminalSizing.ts:152-170`, ghostty `loadGhostty` wait, WS open) | 86 ms desktop, 130 ms mobile (67% and 88% of cold) | stage table; ghostty `load_ms` 48 / 88 ms; hub-warm cell is no faster (96 / 138) so the hub is not in it | Dominant in steady state. Split between create/WASM wait (mark: 48 and 88 ms) and the timer plus rAF plus WS open (INFERRED remainder, about 40 ms) |
| 2 | Resize and forced-redraw on first attach (`connect_to_first_data`) | 208 ms desktop and 212 ms mobile on the first select of a session; 0 on revisit | first-select slice; matches quiet period 200 ms (`session/streamhub/quiescence.go:19`) | Dominant for the first select of each session (50% desktop, 64% mobile of its cold total). Skipped when the negotiated size is unchanged (revisit) |
| 3 | Mux off (`terminal_ws_pool` off, per-stream `StreamTerminal`) | +210 ms every select | B1 vs A1: `connect_to_first_data` 209 vs 0 on every cold select; snapshot cell 336 vs 62 | Large, but B1 also flips the renderer, see rank 5. The 210 ms is the server-side stage, so it is mostly the mux flag, INFERRED |
| 4 | Fit-on-show (resize after connect) | not separable | `connect_to_first_data` is 0 on revisit with mux on; with mux off the 210 ms recurs on every select, so the same stage may include a per-stream resize | Cannot be isolated from rank 3 with these stages |
| 5 | WASM init (ghostty `loadGhostty`) | 48 ms desktop, 88 ms mobile per terminal create (A1 `terminal_create_load`) | `[terminal_create]` mark | Real but offset: ghostty's `first_data_to_paint` is smaller than xterm's (37 vs 85 ms desktop, 17 vs 47 mobile, A1 vs B1) while its create load costs 45 to 90 ms. B1 flips renderer and pool together, so ghostty's net effect alone was not isolated |
| 6 | Remount (`select_to_mount`, the `key={selectedSession.id}` remount) | 6 to 7 ms (3.9 to 4.7% of cold) | stage table | Negligible |
| 7 | Cold hub (first create of the hub on the server) | about 0, or no measurable gain from warmth | hub-warm cell total 146 / 164 vs cold 128 / 148 (hub-warm is not faster; its second page adds load) | Not a lever in steady state. Hub teardown after 5 s is included in the cold revisits, so the cost of a cold hub on revisit is inside the 127 / 148 ms |

Server log check for one cold attach (`rq-seed-05`, 08:23:40, first select): hub created at `.862838`, subscriber attached `.862855`, first `resize negotiated` `.862867`, second `resize negotiated` `.114373` (251 ms later), in the discarded throttled run, so the client-side total there is not used. The second negotiation, about 250 ms after attach, is the resize that follows the handshake vote and includes the 200 ms quiet period. In the revisit at 08:36:46, the two `resize negotiated` lines are 271 ms apart, so the server work is similar, but `connect_to_first_data` is 0 there because the client does not wait on it when the pane size already matches. This is INFERRED from logs, not from a stage that isolates the server wait.

## 4. Hub first-paint: is a snapshot cache reused?

**No on the hub path; it captures fresh on every attach.** VERIFIED by reading the code:

- Browser subscribers attach with `ManualFirstPaint` (`server/services/wsconn/connectrpc_websocket.go:2338`; the hub side is in `session/streamhub/hub.go` around the subscriber-attach path). `attachHubSubscriber` votes the handshake size, which triggers `RequestResize` and `applyNegotiatedSize` (`hub.go:1012` region) with `resize.WithForcedRedraw` (`hub.go:1054`), then a quiescence wait (defaults 500 ms timeout, 200 ms quiet: `quiescence.go:14` and `:19`), then a capture. The resize path is skipped when the negotiated size is unchanged (`hub.go` `RequestResizeNotify`, "returns without resizing (unchanged size ...)", `session/streamhub/resize.go:58-62`).
- First paint: `sendHubInitialSnapshot` (`connectrpc_websocket.go:2397`) calls `hub.FirstPaint` (`hub.go:507`) with `writeHubInitialSnapshot` (`connectrpc_websocket.go:2405`), which captures pane content fresh (`fullStateFrame`, else `CapturePaneContentRaw`).
- The hub's own `lastSnapshot` (`hub.go:250`, read by `currentSnapshot` at `hub.go:483`) only serves subscribers that are not `ManualFirstPaint` (the mux catch-up snapshot).
- The legacy control-mode path does have a cache: `getOrRefreshSnapshot` (`connectrpc_websocket.go:896`), invalidated by the resize nudge.
- Hub teardown grace is 5 s (`hub.go:46`), so a session left for more than 5 s has a cold hub on the next select.

Consequence for Story 3.7: a server-side warm hold can save hub construction and, if size is unchanged, nothing else, because the capture still runs on attach. It cannot remove the 210 ms resize wait on the first select unless it also pre-negotiates the pane size for the viewport. INFERRED.

## 5. Provisional trigger decisions

Rule from the plan: Story 3.3 changes the key only if remount is more than 25% of cold total; Stories 3.7 and 3.4x trigger when server-attributable stages exceed 50% of cold total. "Server-attributable" here is `connect_to_first_data` (the wait after connect for the first server bytes); `mount_to_connect` mixes client work (create, layout timer, rAF) with the WS handshake and is not counted as server. Counting all of `mount_to_connect` as server would exceed 50% in steady state (67% desktop, 88% mobile) but it is dominated by client-side work (rank 1), so I do not. This choice should be re-checked at Task 3.4e. All of these are PROVISIONAL; the final call for 3.7 and 3.4x is Task 3.4e.

| story | measured | verdict |
|---|---|---|
| 3.3 remount | `select_to_mount` p50 6 to 7 ms = 4.7% desktop, 4.1% mobile of cold | **NOT TRIGGERED**: key stays; close with these numbers |
| 3.7 server prewarm | steady-state cold: `connect_to_first_data` share 0%. First select of a session: 50% desktop, 64% mobile (median per-sample share 0.16 desktop, 0.53 mobile; 83% of mobile first selects over 50%) | **NOT TRIGGERED for steady state; PROVISIONALLY TRIGGERED only for the first select of each session on mobile**, and only if first selects matter to the owner. A hub warm-hold alone will not fix it (section 4); it would need a size pre-negotiation |
| 3.4x warm stream registry | same data: steady state 0% server share, so a prefetched stream saves at most the 85 to 130 ms `mount_to_connect`, mostly client-side | **NOT TRIGGERED** at the 50% rule; revisit at Task 3.4e |
| 3.6 ws_pool evaluation | A vs B1: pool on (with ghostty on) cuts cold p50 from 418 to 128 ms desktop and 388 to 148 ms mobile; snapshot from 336 to 62 and 265 to 48 | **EVIDENCE FOR ENABLING**, but B1 flips ghostty too. A pool-only vs renderer-only run was not done, so the pool's own share is INFERRED (the 209 ms `connect_to_first_data` is a server-side stage, which the renderer cannot affect). Story 3.6 should run the clean A/B |

## 6. Story 3.G inputs

Formula from the plan: `ceiling_gain = select_to_mount_p50 + terminal_create_p50`, `predicted_warm_p50 = cold_p50 - ceiling_gain`. Using cold steady-state p50 from A1; `terminal_create` taken both as build only and as build plus ghostty load (the load may be shared once warm, so the second column is the more favourable bound for prewarm).

| viewport | cold p50 | select_to_mount | terminal_create build | build + load | ceiling_gain (build) | predicted warm p50 | ceiling_gain (build+load) | predicted warm p50 |
|---|---|---|---|---|---|---|---|---|
| desktop | 128 | 6 | 3 | 51 | 9 | 119 | 57 | 71 |
| mobile | 148 | 6 | 4 | 92 | 10 | 138 | 98 | 50 |

First-select slice instead of steady state: desktop cold p50 417, predicted warm 408 (build) or 360 (build+load), which is above 300 ms and therefore NO-GO on that slice, because the cost is the server-side 208 ms resize wait, which Terminal-only prewarm does not remove.

Ghostty shares `TerminalPool`: TRUE (Story 1.2, `findings-1.2.md`, as given in the brief).

**Verdict by the rule as written: GO** (predicted warm p50 under 300 ms in both viewports, ghostty shares the pool). **Caveat the owner should see:** the rule is satisfied because cold p50 is already under 300 ms; prewarm would remove 9 to 10 ms (or up to 98 ms if `loadGhostty` is skipped), so the gate does not show Epic 3 prewarm to be worth its cost. The slow tail is the first select per session and a mux-off configuration, neither of which Terminal-only prewarm touches. This is a judgement for the owner; I am not changing the rule.

## 7. Real-browser chrome measurement of the CURRENT legacy layout

Measured in Chrome by DOM geometry (`measureChrome` in the harness, `raw.json` `notes.chrome`), page `/review-queue` with 12 queue items and the review_queue flags off (so this is the legacy layout). The harness writes `queue-<w>x<h>.png` screenshots per run; the A1 pair is not committed because it showed local home paths, so re-run `run --label A1` to regenerate them. VERIFIED.

| | desktop 1440x900 | mobile 390x844 |
|---|---|---|
| global Header present | **no** (`globalHeaderPresent: false`; screenshot shows only the left DrawerNav) | no |
| fixed top chrome | 0 px | 0 px |
| fixed bottom chrome | 0 px | 75 px (`NAV`, BottomNav) |
| content above the first row (page's own sections: Working sessions, statistics, badges) | 433 px = 48% of viewport | 447 px = 53% of viewport |
| first queue row height | 331 px | 413 px |
| rows fully above the fold | 1 (plus 2 partly visible) | 0 (plus 1 partly visible) |
| page height | 836 px | 769 px |

This closes the ADR-041 amendment check: no global Header is mounted on desktop, so the compact variant applies at all widths. On mobile, 75 px of bottom nav plus 447 px of content above the first row leaves no fully visible row above the fold, which is the problem the revamp's tray layout addresses. A mobile screenshot may include the notification-tray element.

Flags on the manual instance (read back with `GetFeatureFlags`, `raw.json` `meta.flagsApplied`): `review_queue_dense_layout` false, `review_queue_prefetch` false, `review_queue_snapshot_first` false (all registered, default off); `mobile_input_layer` true; `terminal_ws_pool` and `ghostty_renderer` default off and set on for runs A1/A2 to mirror the owner's live config (Story 1.2 found both on at `:8543`). The live instance's flags were not read in this story (the live instance is off limits). VERIFIED for the manual instance.

## 8. Code change in this story

One additive web-app change, to produce the `terminal_create` mark the plan asks for: `web-app/src/lib/telemetry/terminalCreateMark.ts` (new, `console.debug("[terminal_create] renderer=... build_ms=... load_ms=...")`) and a few lines in `XtermTerminal.tsx` and `GhosttyTerminal.tsx` that time `new Terminal(...)` through `open()` (and `loadGhostty()` for ghostty). Console only: no analytics event, no behaviour change. `bunx tsc --noEmit` passes. The jest suites for those two components were not run in this story.

## 9. Not verified / open

- Real `claude` TUI output and genuine idle-reason queue items were not used (approval seeds and a fake transcript).
- Mux-off and WASM-init effects are not isolated from each other (B1 flips both flags); Story 3.6 should run pool-only.
- The server-side share of `mount_to_connect` is not separated from client work; a server timestamp for subscribe-to-ack would settle the 3.7 rule at Task 3.4e.
- The 200 ms equality of `connect_to_first_data` and the quiet period is a match of numbers plus code reading, not a traced causal chain.
- Single machine, loopback, no network RTT; first-select slice has only 24 samples per viewport (12 per run).
- The phone-keyboard and real-device cases are out of scope.
