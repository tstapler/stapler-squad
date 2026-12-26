# STACK research: review-queue-revamp

Paths relative to repo root. Confidence: VERIFIED = opened in this session; INFERRED = deduced.

## Recommendation: no new dependency
Everything needed is already in the tree. Reuse the terminal pool, `useMediaQuery`, `useFeatureFlagValue`, vanilla-extract `breakpoints`, and the `ttfp_*` telemetry.

## Existing stack (VERIFIED, web-app/package.json)
react/react-dom ^19 (l.106,108), ghostty-web 0.4.0 (l.103), @connectrpc/connect(-web) ^2.1.1 (l.65-66), @tanstack/react-virtual ^3.13.25 (l.88), react-virtuoso ^4.18.7 (l.112), @vanilla-extract/css 1.21.3 (l.143) + recipes ^0.5.7 (l.89). Bun, `@/lib/nav` routing (.claude/rules/nav-facade.md).

## (a) Terminal time-to-usable

### Findings
1. Queue detail is a modal `SessionDetail` with `key={selectedSession.id}` and `initialTab="terminal"` (web-app/src/app/review-queue/page.tsx:393-407). The key forces a full remount of SessionDetail/SessionDetailView on every item switch, so every switch re-runs mount work even when the terminal is pooled.
2. A terminal pool already exists: `TerminalPoolProvider` keeps up to `maxSize` (default 8, `DEFAULT_TERMINAL_POOL_MAX_SIZE`, web-app/src/lib/terminal/TerminalPool.tsx:96) LRU-evicted xterm entries that survive consumer unmount. `usePooledTerminal(sessionId, dockRef, isVisible)` (TerminalPool.tsx:603) returns `warmRef`; TerminalOutput skips its loading overlay for a warm entry (components/sessions/TerminalOutput.tsx:169,180,613). Eviction skips pinned/docked entries (TerminalPool.tsx:311-322) and may exceed maxSize.
3. Gap: entries become warm only after a user visits them. There is no prewarm/prefetch API (grep for prewarm/prefetch in TerminalPool.tsx: none). Warming next-N items = new `pool.prewarm(sessionId)` that does `getOrCreateEntry` + `registerEntry` without pinning, hooking the stream connect. Needs a bound (queue size independent), e.g. warm set <= 2-3, inside the existing maxSize 8; unpinned new entries are protected only by `UNPINNED_NEW_ENTRY_GRACE_MS` (TerminalPool.tsx:~103), so prewarmed entries need an explicit "prewarmed" protection or they can be evicted before use. Note the GhosttyTerminal vs XtermTerminal split: pool is xterm-typed ("via XtermTerminal", TerminalPool.tsx:6); confirm in Phase 3 whether ghostty path (components/sessions/GhosttyTerminal.tsx, lib/terminal/ghosttyAdapter.ts, rendererPolicy.ts) shares the pool. UNVERIFIED.
4. Transport: `terminal_ws_pool` flag (default off) multiplexes streams over a few sockets (/api/ws/terminal-mux). ADR-033 measured first output ~0.45 s per-stream vs <50 ms pooled for 13 terminals (docs/reference/terminal-ws-pool.md:3). This is likely the single largest cold-connect win; enabling/rolling it is a flag flip (Settings -> Features), no code. A process-wide gate allows only 4 connects in flight, foreground first (doc, Failure behaviour); mux limits 64 streams/socket, 256 KiB credit/stream. Prefetch streams count against these.
5. Existing measurement to reuse: `ttfp_connect`, `ttfp_first_data`, `ttfp_first_paint` (web-app/src/lib/telemetry/terminalLatency.ts:20-22,126,141; documented docs/reference/terminal-latency-telemetry.md:33). Mounted-at to first paint; add a `warm: boolean` label and a select-click start timestamp (current metric starts at terminal mount, not at item click, so it misses SessionDetail remount cost). Dashboards: `ssq-terminal-experience` (docs/how-to/find-terminal-input-lag.md).
6. Snapshot-first paint: `useTerminalSnapshot(sessionId, enabled)` (web-app/src/lib/hooks/useTerminalSnapshot.ts:73) already fetches last N lines as ANSI->HTML with 5 s shared TTL for card previews. Reusable as an instant "last frame" placeholder for the cold path and as a row preview, no new dep. Also `resyncGate/resyncPolicy`, `preSizing.ts`, `TerminalDimensionCache.ts`, `handshakeDims.ts` in lib/terminal already target fit/size-before-connect latency; read before adding anything (they influence "WASM init vs connect" question).
7. Default tab: `initialTab` is a prop; SessionDetailView defaults "info" (components/sessions/SessionDetailView.tsx:386) while the queue overrides to "terminal". Tab type `SessionDetailTab` includes "summary" (SessionDetail.tsx:36), a lighter candidate for open question 4 (decision for design review, not stack).

### Patterns to apply
- Stop remounting: drop `key=` churn or lift the terminal dock out of the keyed subtree so the pooled entry re-docks rather than rebuilds (INFERRED; verify cost with React profiler).
- Prewarm via `requestIdleCallback`/idle after selection settles; cancel on rapid j/k to avoid churn (use existing 4-connect gate).
- Use `useFeatureFlagValue(name, scope, fallback)` (web-app/src/lib/hooks/useFeatureFlagValue.ts:33) for two separate flags: new layout and prefetch (requirement: live-settable, no env).
- React 19 `startTransition`/`useDeferredValue` for the list-to-detail switch; no library needed.

## (b) Dense responsive layout

- Styling: vanilla-extract, colocated `.css.ts`, tokens from `styles/theme` (`vars`), `recipe()` for variants (docs/reference/css-architecture.md:1-40). Existing: web-app/src/app/review-queue/page.css.ts, components/sessions/ReviewQueuePanel.css.ts (ReviewQueuePanel.tsx is 1961 lines; extract row component into new file rather than growing it; revive file-length 1000 limit is Go-only but jscpd gate applies, CLAUDE.md).
- Breakpoints are typed literals, not tokens: `breakpoints` {sm 640, md 768, lg 1024, xl 1280, outer 390, fold 600, inner 900} (web-app/src/styles/theme-contract.css.ts:199-207); use in `@media`/`@container` rules. JS side: `useMediaQuery(query)` (web-app/src/lib/hooks/useMediaQuery.ts:6) for mobile vs desktop structure; `useMobilePane.ts` exists in the same dir.
- Viewport: page already uses `calc(var(--viewport-height, 100dvh) - var(--header-height))` (app/review-queue/page.css.ts:7,70-71,80-81), i.e. a `--viewport-height` var (presumably visualViewport driven, mobile keyboard). `--header-height` is the shared knob: a compact queue-mode header = override this var on the page wrapper rather than editing `components/layout/Header.tsx` (protects other routes). Verify where `--viewport-height` is set. UNVERIFIED.
- Long lists: both @tanstack/react-virtual and react-virtuoso are already deps; queue is tens of items so virtualization likely unnecessary; do not add.
- Touch targets: keep >=44px hit areas even in dense rows (owner standing mobile+desktop requirement); density via typography/line-clamp and chips, not shrinking controls.
- Mockups: plain HTML under project_plans per ui-html-mockup skill; no framework.

## Reuse checklist
TerminalPoolProvider/usePooledTerminal (extend with prewarm), terminalLatency.ts (add warm label + click-start), useTerminalSnapshot (placeholder/row preview), useFeatureFlagValue (2 flags), useMediaQuery, breakpoints, `--header-height`/`--viewport-height` vars, existing tests in app/review-queue/__tests__ (auto-advance, focus, ownerAction) as regression guard.

## Open for later phases
Which of connect / WASM init / server capture dominates (need profile; ttfp_* split answers it); whether ghostty path uses the pool; whether terminal_ws_pool is currently on in the live instance.
