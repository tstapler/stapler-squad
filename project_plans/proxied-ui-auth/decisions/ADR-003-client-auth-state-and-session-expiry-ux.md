# ADR-003: Tri-state client auth, `next=` preserved on every redirect, in-place expiry overlay

**Status**: Proposed (revised after architecture and adversarial review, 2026-11-25)
**Date**: 2026-11-25
**Feature**: proxied-ui-auth

## Context

`AuthContext` sets `authEnabled:false` on any status fetch error, and the login page then does `router.replace("/")`, so a proxy hiccup (or the proxy's own sign-in HTML breaking `res.json()`) looks like "auth off". The 401 interceptor (`web-app/src/lib/config.ts`) hard-navigates to `/login` without `next`, discarding drafts; the server middleware redirect also drops the target. `markAuthRequired()` and `WsUnaryPolicy.parked` latch until reload. Header (wide) and BottomNav (phone) each gate Account separately. `@/lib/nav` exports hooks plus `replaceHash`, `pushHistoryMarker`, `pushTrayEntry`; it has no imperative navigate, and the interceptor is not a React module. A browser WebSocket hides a 401, so a terminal-only page may never reach the ConnectRPC interceptor.

## Decision

1. `AuthContext` gains `loadState: "loading" | "error" | "ready"`. Nothing navigates on `error`. New `AuthState` fields (`method`, `expiresInSeconds`, `loginMethods`, `loadState`) are optional with safe defaults. Nine suites reference `@/lib/contexts/AuthContext` on `origin/main` (`git grep -ln "contexts/AuthContext" origin/main -- 'web-app/src/**/*.test.*'`, plus `main.test.tsx`): `RootShell.test.tsx` and `main.test.tsx` (each mocks only `AuthProvider`, no `useAuth`), `SessionServiceContext.test.ts`, `OmnibarContext.test.tsx`, `Header.test.tsx`, `BottomNav.test.tsx`, `account/__tests__/page.test.tsx`, `ConfigPageContent.test.tsx`, `pathname-characterisation.test.tsx`. A shared mock helper replaces per-file shapes and the gate is the full `cd web-app && bunx jest --no-coverage`, not a file list. Mounting `ExpiryBanner`/`SessionExpiredOverlay` in the shell requires updating `RootShell.test.tsx` and `main.test.tsx`.
2. `getAuthStatus` checks `content-type` and treats non-JSON as `error`; fetches use `cache: "no-store"`; status refreshes on `visibilitychange`/`pageshow`/focus and at most every 30s.
3. Only the login page redirects to `/` (when authenticated) and only the interceptor/server middleware redirect to `/login`, always with `next=` (path+query+hash client-side, path+query server-side), validated by a client `safeNextPath` that mirrors the hardened server function (ADR-006). 401 from `/auth/*` never redirects. A module-level guard allows one redirect per load: it resets on reload and is cleared whenever a status fetch returns `authenticated:true`, so a second expiry after re-login in the same tab still redirects or opens the overlay (`sessionStorage` would outlive the load and silence it). The guard is scoped to the same page load and the same `next`. `next` is carried only in browser URLs, never in the copyable shell command.
4. The interceptor reaches navigation through a new facade export `assignLocation(path)` in `@/lib/nav` (a deliberate hard navigation, so the stream latches reset). It touches `history.ts`, `impl.types.ts`, `impl.router.tsx`, `impl.memory.tsx`, `index.ts`, `testing-mock.ts`, `__tests__/exports.test.ts` and `__tests__/nav-contract.tsx`. Tests stub `window.location.assign`.
5. A 401 on an interactive page shows an in-place `SessionExpiredOverlay` (role `alertdialog`, focus managed, no state cleared). The same handler runs when `ExpiryWarning === "expired"` and a confirming status refetch returns `authenticated:false`, so WebSocket-only pages are covered. After re-auth the page does a full reload to clear the latches.
6. Pre-expiry: non-modal banner at 10 and 2 minutes (announced via `role="status"` at thresholds only), with a copy action. Minute-granular text; sessions with more than 48h left show "Signed in" without a countdown.
7. One `AuthIndicator` chip with a disclosure popover (`aria-expanded`, not `role=menu`) in `Header.tsx`, and a matching row in the BottomNav More sheet. `BroadcastChannel("ssq-auth")` is a guarded hint that triggers a refetch; focus refresh remains the reliable path.

## Alternatives rejected

- Keep hard redirect on 401: loses in-flight input.
- Reset the stream latches instead of reloading: riskier, no user-visible benefit.
- Sliding expiry: a background poll would keep a stolen cookie alive; the fixed TTL stays.
- Countdown every second: re-render and screen-reader noise.
- `window.location.href` straight from `config.ts`: works but bypasses the facade's intent and cannot be mocked uniformly.

## Consequences

The first paint shows a neutral skeleton while `loading`. Server-side stream revocation is not added; logout closes the client's sockets (see ADR-002).
