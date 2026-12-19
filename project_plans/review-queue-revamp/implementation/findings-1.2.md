# Findings 1.2: flag and renderer facts (spike)

Date: 2026-12-16. Worktree base `aeb647e51`. Paths relative to repo root. VERIFIED = command run or line opened this session.

## Fact 1: live `terminal_ws_pool` and `ghostty_renderer` values (owner instance `:8543`)

**Both are ON (`enabled:true`) globally.** VERIFIED, read-only call (no mutation, no restart):

```
curl -s -m 5 -X POST -H 'Content-Type: application/json' -d '{}' \
  http://localhost:8543/api/session.v1.SessionService/GetFeatureFlags
```

Parsed output (name -> enabled): `terminal_ws_pool` -> true, `ghostty_renderer` -> true, `mobile_input_layer` -> true. The RPC is a unary read (`proto/session/v1/session.proto:579`); the Connect path needs the `/api` prefix (the unprefixed path returns the SPA HTML). No `review_queue_*` flags exist yet (expected: Story 4.1 registers them).

Caveats (UNVERIFIED parts):
- This is the server's global value. A per-scope override, or a browser's `localStorage` `ssq:flag:*` preload (`web-app/src/lib/features/flagStore.ts:18` persists only `unary_over_ws`, `unary_over_ws_remote`, `terminal_ws_pool`), could differ for a given browser. Which value a specific phone/desktop tab uses was not observed.
- Effective renderer on a phone: `resolveRenderer` (`web-app/src/lib/terminal/rendererPolicy.ts:11-15`) returns xterm when ghostty is on but the mobile input layer would attach and is off. With `mobile_input_layer` on (live) ghostty is used on phones too. Ghostty chunk/WASM failure falls back to xterm (`web-app/src/lib/terminal/TerminalPool.tsx:435-440`).
- Defaults in code are both off: flag specs at `server/services/flagsvc/feature_flag_specs.go:163` (`terminal_ws_pool`) and `:179` (`ghostty_renderer`); the owner has turned both on.

Consequence for Story 3.G: the owner's instance runs ghostty, so the pool-sharing answer below decides GO/NO-GO.

## Fact 2: does `GhosttyTerminal` share `TerminalPool`? YES (renderer swap inside the pool)

VERIFIED by reading source:
- `web-app/src/lib/terminal/TerminalPool.tsx:412-424`: `TerminalPoolProvider` picks `Renderer` once per page load as `GhosttyTerminal` or `XtermTerminal` from `ghostty_renderer` + `mobile_input_layer` + `shouldAttachMobileInput()`.
- `web-app/src/components/sessions/GhosttyTerminal.tsx:50` doc comment: it mirrors the `XtermTerminal` surface "so the pool can swap renderers on the `ghostty_renderer` flag alone".
- `TerminalPool.tsx:91-93`: ghostty is a lazy chunk fetched only when the flag is on; `:111` has a WASM init budget with automatic fallback to xterm.
- Pooled entries are renderer-typed at provider level, so `prewarm()` (Story 3.4) creates whichever renderer the page chose. Residual risk: ghostty WASM init cost counts toward `terminal_create` (Story 1.3 must record it with ghostty on, since that is the owner's live config), and the mid-session xterm fallback discards pooled terminals (`TerminalPool.tsx:417`).

Story 3.G rule input: "ghostty path shares `TerminalPool`" = TRUE, so the arithmetic alone decides the verdict.

## Fact 3: `viewport-fit=cover` is set

VERIFIED: `web-app/index.html:5` `<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=5, viewport-fit=cover" />`; pinned by `web-app/build/__tests__/html-shell.test.ts:15,45`. The live server also serves it (the HTML returned by the live `:8543` SPA fallback contains the same meta tag). Safe-area vars exist: `web-app/src/app/globals.css:95-97` (`--safe-area-*: env(safe-area-inset-*, 0px)`); `BottomNav.css.ts:13` pads `max(env(safe-area-inset-bottom), 8px)`.

## Fact 4: where `--viewport-height` is set

VERIFIED:
- Default: `web-app/src/app/globals.css:102` `--viewport-height: 100dvh;` (fallback before hydration).
- Runtime: `web-app/src/components/providers/ViewportProvider.tsx:55` sets `--viewport-height` to `visualViewport.height` px on `resize`/`scroll` (and `--keyboard-height` at `:54`), inside `requestAnimationFrame`.
- Local override: `web-app/src/components/backlog/detail/JumpToSessionPanel.css.ts:125,131` (scoped, also zeroes `--header-height` at `:126`, the only place that does).
- Consumers relevant here: `web-app/src/app/review-queue/page.css.ts:7,70-71`.

## Open items handed to later stories

- Per-browser effective flag values (localStorage preload) were not observed; Story 1.3's harness should log `renderer`/`ws_pool` from the console debug line per run.
- Task 1.1sb (beacon check on `/actuator/terminal-latency`) is NOT done here: it needs Story 1.1s code and a manual instance.
