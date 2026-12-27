# Stack research: proxied-ui-auth

Confidence labels: VERIFIED = opened in this worktree; INFERRED = reasoned from code, not run.

## Go WebAuthn
- Library: `github.com/go-webauthn/webauthn v0.16.1` (go.mod:32), go 1.26.6. VERIFIED.
- `server/auth/webauthn.go` `Handler` keeps a map of `*webauthn.WebAuthn` per RP ID, chosen per request by `webauthnForHost` from `r.Host` (port stripped) using `hostnameMatchesRPID` (exact or label-boundary subdomain). VERIFIED.
- Unknown hosts are registered on demand only if `hostnameValidator` (DNS ownership check) passes, behind a negative cache and per-IP limiter (`hostname_guard.go`). A proxy host would fail a LAN DNS ownership check unless the validator is extended or the host is pre-registered via `RegisterHostname`. INFERRED from code.
- Origins: `main.go:1688-1693` builds `https://<rpID>:<remotePort>` (remote listener, :8444) plus `https://localhost:<remotePort>`. `originForHost` (webauthn.go ~L190) derives a new origin by copying scheme AND PORT from `origins[0]`. go-webauthn needs exact origin match (no wildcards). A proxy origin `https://<proxy-host>` (no port) therefore cannot be produced by the existing path; Phase 2 needs an explicit origin (config-driven, e.g. trusted-proxy host list) rather than `originForHost`. VERIFIED code, INFERRED conclusion.
- Config knob: `passkey_rp_id` (`config/config.go:249`), flag override at `main.go:353`.
- Wiring: `NewHandler` is only built in `initRemoteAuth` (main.go:1479-1491), remote listener only. The local listener (`local_auth.go:52`) registers `NewLocalLogin` + `RegisterLocalLoginRoutes(mux, l, withStatusRoute)` with no `Handler`, matching requirements ("h.wa is nil"). Phase 2 must construct a Handler (or per-origin WebAuthn instance) on the local listener, bound to the proxy host as RP ID/origin, behind a flag.
- Register-begin handler also has an Origin CSRF check against `https://<primaryDomain>[:remotePort]` (handlers.go:406-420); it skips when primaryDomain is empty, but would reject the proxy origin if primaryDomain is set. Needs a proxy-aware variant.
- Browser side: `@simplewebauthn/browser ^13.3.0` (web-app/package.json:86); `web-app/src/lib/auth/passkey.ts` flattens `options.publicKey`. WebAuthn needs a secure context: the proxy origin is HTTPS so fine; plain `http://localhost` also counts as secure. RP ID must be a registrable-suffix of the page host (page host `<proxy-host>`, RP ID equals it or a parent). Passkeys are origin/RP-ID bound, so a passkey registered on :8444 is not reusable on the proxy origin.

## Cookie / session
- `server/auth/session.go`: `AuthCookieName = "cs_auth"`; `SessionManager` with `CreateAuthSessionTTL(ttl)`, `ValidateAuthSession`, `RevokeAuthSession(token)` (server-side revoke exists), `RevokeAllSessions`; sessions persisted to disk; `authSession` has `CreatedAt`/`ExpiresAt` but there is no accessor that returns expiry, so `/auth/status` needs a new `SessionManager` method (e.g. `AuthSessionExpiry(token)`). VERIFIED.
- Passkey cookie (handlers.go:379-386): `HttpOnly`, `Secure: true`, `SameSite=Strict`, `MaxAge=AuthTokenTTL()`. Logout clears with the same attributes (handlers.go:285).
- Local-login cookie (localtoken.go:131-143): TTL `localLoginSessionTTL = 12h`, `HttpOnly`, `Secure: r.TLS != nil` (false behind TLS-terminating proxy), `SameSite=Lax`. Clearing the cookie on logout must reuse the same Name/Path/attributes.
- Status (`LocalLogin.status`, localtoken.go:73-86) returns only `auth_enabled, has_credentials=false, authenticated, setup_active`. Extend additively with `method` and expiry. Expiry as server-computed `expires_in_seconds` avoids client/server clock skew (recommendation, INFERRED).
- Logout must be POST (SameSite=Lax permits top-level GET navigation cross-site).

## Web app
- Not Next at runtime: no `next` dependency in package.json; Bun-based custom build in `web-app/build/` (`build.ts`, `dev.ts`, `dev-server.ts`). React ^19, TypeScript ^5.9, vanilla-extract (`@vanilla-extract/css 1.21.3`, `recipes`), Jest ^30 + `@testing-library/react ^16.3` + `user-event ^14.5`. `"use client"` pragmas remain in files. VERIFIED.
- Routing facade `web-app/src/lib/nav` (index.ts, impl.router.tsx, impl.memory.tsx, testing-mock.ts); import `useRouter/usePathname/useSearchParams/Link/Redirect` from `@/lib/nav` only (ESLint-enforced). New pages need a row in `web-app/src/app/route-meta.ts`. Jest: mock `@/lib/nav` spreading `jest.requireActual("@/lib/nav/impl.memory")`.
- Login UI: `web-app/src/app/login/page.tsx` (138 lines; uses `useAuth()`, `registerPasskey`, `loginWithPasskey`, styles in `login.css.ts`); account page `src/app/account/page.tsx` + `account.css.ts`; header `src/components/layout/Header.tsx` (194 lines).
- Auth state: `web-app/src/lib/contexts/AuthContext.tsx` (`AuthState {authEnabled, authenticated, hasCredentials, setupActive, loading}`, `refresh`, `logout`) fed by `getAuthStatus` in `src/lib/auth/passkey.ts`. Extend the state with `method` and expiry fields; token mode is today indistinguishable from passkey mode with no credentials (`auth_enabled && !has_credentials`), so add an explicit `method` field (`"token" | "passkey" | none`) rather than inferring.
- Existing browser-API usage: `visibilitychange` is already used (`components/sessions/useVisibilityResync.ts`, a reusable pattern for refetching status on tab focus); no `BroadcastChannel` use found. Both are universally supported in current browsers; BroadcastChannel is same-origin only (fine) and should be feature-checked for SSR/jest (jsdom lacks it, mock or guard).
- Clipboard for the copyable command: `navigator.clipboard.writeText` needs a secure context (proxy HTTPS is; guard and fall back to selecting the text).

## Tests
- Server: Go tests in `server/auth/localtoken_test.go`, `server/server_hostguard_test.go:134` shows how to stand up local-login routes against a test server, a good base for status/logout tests. Follow `t.Parallel()` rule.
- E2E (`tests/e2e`): Playwright + Allure; spec starts with `// @feature ...`; no `waitForTimeout`; ARIA/`data-testid` locators; use `baseUrl()` from `helpers/base-url.ts`. `helpers/test-server.ts` supports `remoteAuth` (HTTPS passkey listener, private CA) as in `login-static-assets.spec.ts`; no token-mode/trusted-proxy variant exists, so token-mode UI coverage needs either a new `TestServer` option or Jest component tests with a mocked status endpoint plus Go integration tests. Playwright's virtual authenticator (CDP `WebAuthn.addVirtualAuthenticator`) can cover passkey flow on a remote-auth server (INFERRED, not tried).
- Registry: new routes/RPCs need `make registry-generate`; new Go files need `make gazelle`.

## Gaps
- Did not read PR #1826's trusted-proxy host code (not present in this worktree's greps: no `TRUSTED_PROXY` hits in `*.go`), so how a forwarded Host reaches handlers is unverified here.
- Phase 2 feasibility not run; only code-read.
