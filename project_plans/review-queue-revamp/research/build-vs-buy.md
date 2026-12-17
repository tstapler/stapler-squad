# Build vs Buy: review-queue-revamp

Date: 2026-12-16. Evidence: `web-app/package.json`, `web-app/build/budgets.json`, `web-app/.jscpd.json`, `web-app/src/lib/terminal/TerminalPool.tsx`, `web-app/src/components/sessions/SessionList.tsx`. Library figures are from web search (bundlephobia: [@tanstack/react-virtual ~10.5 kB gz](https://bundlephobia.com/package/@tanstack/react-virtual), [react-virtuoso ~19.4 kB gz](https://bundlephobia.com/package/react-virtuoso)); download counts from search were inconsistent and are not relied on. No data was found for `@use-gesture/react` (UNVERIFIED).

## Already in the repo (check first)

| Capability | In-repo asset | Status |
|---|---|---|
| Virtualization | `@tanstack/react-virtual` (row mode) and `react-virtuoso` GroupedVirtuoso (card mode) both used in `SessionList.tsx`; `VirtualHistoryList.tsx` | Both libs already in the bundle; zero new bytes |
| Terminal warm pool with LRU | `src/lib/terminal/TerminalPool.tsx` (799 lines): `DEFAULT_TERMINAL_POOL_MAX_SIZE = 8`, `evictLRU` (skips pinned/docked), `warmRef` ("warm switch, no spinner" contract), keepalive, fit-on-show | Exists and has tests (`TerminalPool.keepalive/overcommit/fitOnShow`) |
| WS pool | `terminal_ws_pool` flag (`docs/reference/terminal-ws-pool.md`) | Exists; bounds concurrent streams |
| Touch gestures | `src/lib/terminal/gestureMachine.ts` (pure state machine, terminal scroll/select) | Terminal-specific, not a row-swipe primitive |
| Drag | `@dnd-kit/core` | Present; not a swipe-to-act library |
| Primitives | Radix accordion, dialog, slot, tabs, tooltip | Accordion/Dialog usable for collapsing sections and bottom sheets |
| Animation/gesture libs | none (no framer-motion, use-gesture, react-swipeable, vaul) | Would be net-new dependency |

Key finding: the warm-pool algorithm (LRU eviction, pin counts, a bounded size) already exists. The question is whether the review queue uses it for next-N prefetch, not whether to build one. Whether `TerminalPool` can prefetch an unmounted consumer (pre-create entry without a visible portal) is INFERRED to need a small addition; confirm in Phase 3.

## (a) Terminal warm pool / prefetch / snapshot-first paint

1. **OSS library**: none fits. Terminal pooling is specific to ghostty-web + this WS protocol. An LRU util (`lru-cache`, `quick-lru`) would only replace a ~10-line eviction loop that already exists and has pin/dock semantics a generic LRU does not model.
   - Verdict: Not recommended.
2. **SaaS/managed**: N/A.
3. **LLM-bespoke vs battle-tested algorithm**: the risky part is eviction correctness (evicting a displayed or mid-render entry). The in-repo code already encodes those lessons (see comments at `TerminalPool.tsx:103`, `:314`). A fresh bespoke warm set would repeat solved bugs. A generic LRU lib would not know about pins.
   - Verdict: bespoke from scratch Not recommended.
4. **Adapt in-repo (TerminalPool + `warmRef` + terminal WS pool)**:
   - Pros: eviction, pinning, warm-switch no-spinner contract, tests already present; bounded by `maxSize` (default 8) and the WS-pool cap satisfies the "bounded concurrent streams" NFR; no bundle growth.
   - Cons: prefetch of non-visible entries is new behavior; the pool may "exceed maxSize rather than evict on-screen" (line 318), so a prefetch policy needs its own smaller cap (e.g. 2-3 next items) and must cooperate with WS-pool limits; ghostty WASM init vs connect cost unknown until profiled.
   - Verdict: **Recommended** (thin prefetch policy layer on top of TerminalPool, flag-gated separately as the requirements ask).
   - Snapshot-first paint (static last frame, then attach): no library; needs a server or client cache of the last frame. Build in-house, but only if profiling shows the pool alone misses the p50 < 300 ms target. Viable, deferred.

## (b) Virtualized dense list

1. **OSS**: TanStack Virtual (headless, row mode) and react-virtuoso (grouped, variable height, sticky group headers) are both already installed and proven in `SessionList.tsx`. Adding react-window or others would be a third lib.
   - Pros: zero bundle growth; maintained; variable-height rows supported; `SessionList.measure.test.tsx` shows a jsdom testing pattern.
   - Cons: two libs already (duplication of approach); jsdom needs measurement mocks.
   - Verdict: **Recommended**: reuse `@tanstack/react-virtual` (headless, matches custom dense row markup and avoids Virtuoso's 19 kB paths being the only consumer). Note the queue is "tens of items" (requirements NFR), so virtualization may be unnecessary; plain rendering with `content-visibility: auto` may suffice. Decide after the dense row design lands; do not add it speculatively.
2. SaaS: N/A.
3. Bespoke virtualizer: Not recommended; scroll-anchor, resize and focus-retention bugs are well known.
4. **Fork SessionList.tsx logic**: Not recommended as a copy. `SessionList.tsx` is large and the jscpd gate (threshold 0.14%, minLines 20 / minTokens 200) flags copy-pasted hooks/effects. Extract a shared hook only if two real consumers exist; otherwise call `useVirtualizer` directly (a few lines).
   - Verdict: Not recommended (copy); Viable (extract shared hook).

## (c) Gesture/swipe triage and collapsing headers

1. **OSS**:
   - `@use-gesture/react` (+ optional `@react-spring/web`): mature, but new dependency (size UNVERIFIED, expected ~10 kB gz) and touch-vs-terminal gesture conflicts must be managed. Verdict: Viable if swipe-to-triage ships.
   - `react-swipeable`: small, swipe-only. Verdict: Viable, smaller than use-gesture.
   - `@dnd-kit/core` (installed): drag, not swipe-to-reveal; poor fit. Not recommended for swipes.
   - Radix Accordion/Dialog (installed): suited to collapsible sections and sheet-like detail; Radix has no swipe or collapsing-header primitive. Recommended for collapse/expand sections.
   - `vaul` (bottom drawer): new dep; only if a bottom sheet is chosen in mockups. Defer.
2. SaaS: N/A.
3. **Bespoke**: Collapsing header on scroll is simple CSS (`position: sticky`, `IntersectionObserver` or scroll-timeline); no library needed. Swipe is the risky algorithm (axis locking, velocity, cancel on vertical scroll, conflict with browser back-swipe and overscroll). A hand-written one is a known bug source; LLM-generated gesture code typically misses edge cases. If swipe triage is adopted, use a library, not bespoke.
   - Verdict: collapsing header bespoke CSS/IO **Recommended**; swipe bespoke Not recommended.
4. **Adapt `gestureMachine.ts`**: pure and well tested, but encodes terminal-specific states (SELECTING, COASTING) and a slop-px model. Reusing it for row swipes couples queue UI to terminal input code. Verdict: Not recommended (borrow the pure-state-machine design idea only).

Swipe note: requirements list "swipe-through card stack" only as an alternative, not a decision. Defer the dependency choice until the owner picks a mockup variant; if tap-based triage (buttons in a bottom tray, existing `TrayOverflowMenu`/`WindowTabStrip` patterns) wins, no gesture lib is needed.

## Budgets and gates

- `web-app/build/budgets.json`: initial JS growth gate is <= 1 KB vs main (`initialJsBytes: 1024`); total JS growth <= 48 KB; lazy chunk growth <= 4 KB. Any new library (use-gesture, vaul, react-swipeable) must be code-split into a lazy chunk or it fails the initial-JS growth gate. Reusing TanStack Virtual, Virtuoso, Radix, and TerminalPool adds approximately zero.
- `web-app/.size-limit.json` is a legacy 8 MB total tripwire; not the binding constraint.
- jscpd: threshold 0.14% with minLines 20 / minTokens 200. Avoid forking list/row code from `SessionList.tsx`/`SessionRow`; extract shared hooks/components instead. New heavily-mocked test files add small irreducible baseline growth (project notes margin is thin).

## Summary of verdicts

| Need | Recommended | Viable | Not recommended |
|---|---|---|---|
| Warm pool/prefetch | Adapt TerminalPool + WS pool (flag-gated small prefetch cap) | Snapshot-first paint (build, only if profiling demands) | New LRU lib; from-scratch pool |
| Dense list | Reuse `@tanstack/react-virtual` (or skip virtualization at tens of items) | Shared hook extraction | Copying SessionList; bespoke virtualizer; third virtualization lib |
| Collapsing header | Bespoke CSS sticky/IntersectionObserver | Radix Accordion for collapsible sections | Heavy animation lib |
| Swipe triage | Defer until mockup decision | `react-swipeable` or `@use-gesture/react` (lazy chunk) | Bespoke swipe; reusing `gestureMachine.ts`; dnd-kit |
