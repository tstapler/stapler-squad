# Pitfalls: proxied-ui-auth

Evidence is from the repo at the current worktree HEAD. VERIFIED = file read. INFERRED = reasoning, not run.

## Ranked risks

| # | Severity | Risk | Design against |
|---|---|---|---|
| 1 | HIGH | Phase 2 first-passkey bootstrap takeover | See 3a |
| 2 | HIGH | `authEnabled=false` on fetch error leaves protected UI "open" and causes flashes or loops | See 4 |
| 3 | HIGH | Phase 2 RP ID / origin wrong behind the proxy, or RP ID registered via Host header | See 3b-3d |
| 4 | MED | Logout CSRF and cookie scoping (host-only cookie, Lax, no Secure) | See 2 |
| 5 | MED | Status endpoint leaks to unauthenticated callers | See 1 |
| 6 | MED | Copyable command mistakes (unknown workspace, shell history, TTL) | See 6 |
| 7 | MED | Last-passkey lockout and "revoke all sessions" side effect | See 3e |
| 8 | LOW | Tests: no-auth e2e servers, timers, AuthContext mocks | See 5 |

## 1. Auth-state UI leaks

Current behavior (VERIFIED): `LocalLogin.status` (`server/auth/localtoken.go:72-84`) returns four booleans to any caller with no auth. The passkey `status` (`server/auth/handlers.go:93-122`) does the same, including `has_credentials` and `setup_active`.

- **Unauthenticated disclosure**: new fields must be returned only when `authenticated` is true. Unauthenticated callers get the existing four fields plus at most `method` of the *listener's* mode (token or passkey), which the login page needs. Do not add `session_expires_at`, session count or credential count for anonymous callers. `has_credentials` and `setup_active` already tell an anonymous caller whether a bootstrap window is open; do not add to that.
- **`method` reveals token mode**: unavoidable, since the login page must render the right flow. Accept it: mode is not a secret, and the token itself never appears. Do not return per-session detail such as the cookie's session ID or token prefix.
- **Expiry is per-cookie, not global**: return it only for the session in the presented cookie, never any other session's. Expiry for a *Bearer token* caller must be absent (the token does not expire); do not synthesize a time.
- **Timestamp vs remaining seconds**: expiry does not enable fixation (the cookie value is server-generated, 128-bit hex via `randomHex(16)`, `localtoken.go:92`). The real hazard is clock skew. Return `expires_in_seconds` plus an absolute `expires_at`; compute the countdown client-side from `Date.now() + expires_in*1000` at fetch time, so browser skew does not matter. Re-sync on each status refresh (>=30s per NFR).
- **Cache headers**: the status response has no `Cache-Control` today (`jsonResponse`, localtoken `status`). Add `Cache-Control: no-store` and `Vary: Cookie`, because the proxy may cache a GET and show one user's authenticated state to another visit. INFERRED; the proxy's caching behavior is unknown.
- **No oracle via error text**: `exchange` returns one message for invalid, expired and used codes (`localtoken.go:127-130`). Keep that when adding logout and metrics labels (no code values in labels or logs).

## 2. Logout CSRF and cookie attributes behind a TLS proxy

Current cookies (VERIFIED):
- Local login: `Path=/`, `HttpOnly`, `Secure: r.TLS != nil`, `SameSite=Lax`, host-only (no `Domain`), `MaxAge=43200` (`localtoken.go:136-144`).
- Passkey: `Secure: true`, `SameSite=Strict` (`handlers.go:289-291, 384-386`).

Pitfalls:
- **Secure never set behind a proxy.** The proxy terminates TLS, so `r.TLS == nil` and the cookie is sent without `Secure`. Browser-to-proxy is HTTPS, so the practical risk is low, but the cookie would also be sent to plain-HTTP `http://localhost:8543` and to *any* `localhost:<port>` server (host-scoped cookie, no port isolation; the code comment at `localtoken.go:15-16` says so). Options: set `Secure` when `r.TLS != nil` **or** a trusted-proxy request carries `X-Forwarded-Proto: https`, but only if the proxy header is already trusted by HostGuard (do not trust it from arbitrary callers, or an attacker could set `Secure` and make the cookie un-settable over HTTP; low impact but still wrong). Do not set `Secure` unconditionally: browsers do treat `http://localhost` as secure context for `Secure` cookies in Chromium and Firefox, but Safari does not, so the local listener could break on Safari. INFERRED.
- **Logout CSRF with Lax.** `SameSite=Lax` blocks cross-site POST cookies but not top-level GET navigation. Logout must be `POST` only (mux pattern `POST /auth/logout`), never GET. Clearing the cookie from a cross-site form POST is blocked under Lax; still check `Origin` against `Host`/forwarded host when the header is present, mirroring `generateInvite` (`handlers.go:406-420`). Note that check compares to `h.primaryDomain` and so will not fit the proxy host; derive the allowed origin from the request's trusted host instead of reusing it blindly.
- **Clear attributes must match the set attributes.** A clearing `Set-Cookie` needs the same `Name`, `Path=/`, and (if any) `Domain`, with `MaxAge=-1`. The passkey logout clears with `Secure: true, Strict`; a local logout that copies it exactly would still clear (attributes other than Path/Domain do not need to match) but diverge confusingly. Write one shared cookie-builder used for set and clear.
- **Revoke server-side.** Clearing only the cookie leaves a stolen cookie valid 12h. Call `RevokeAuthSession(token)` (exists, `session.go:211`) as passkey logout does (`handlers.go:278-281`). Answers open question 3: revoke.
- **Logout must not revoke the Bearer token** and must tolerate a request with no cookie (idempotent 200).
- **Subdomain scoping.** The proxy addresses ports as `<port>--main--...` subdomains. Host-only cookies are scoped to one exact host, so the `8543--...` host gets its own cookie and other forwarded ports (other dev servers) do not receive it. Good: never set `Domain=`, which would share the session across every forwarded port on the workspace domain. But the reverse also holds: a dev app on a sibling subdomain can set a *domain* cookie named `cs_auth` that shadows ours on a shared parent. Cookie tossing is possible only if the proxy's parent domain is not a public-suffix entry. Mitigation: consider a `__Host-` prefix (requires `Secure`, `Path=/`, no `Domain`); it blocks tossing but needs `Secure`, so it only works if the proxied-TLS case sets `Secure`. Treat as an option, not a requirement; the rename would invalidate existing cookies and require both listeners to read both names.
- **Stale cookie after logout in another tab**: other tabs keep rendering "signed in" until the next status refresh. Use `BroadcastChannel` or `storage` event (answers open question 4: yes, cheap, but only a hint; the status call stays the source of truth).

## 3. WebAuthn pitfalls (Phase 2)

How the code works today (VERIFIED, `server/auth/webauthn.go:93-187`): RP ID and origin are derived from `r.Host` in `webauthnForHost`. RP IDs are matched by a label-boundary suffix test (`hostnameMatchesRPID`). An unknown hostname is registered as a new RP ID if `hostnameValidator` passes (DNS ownership check), rate-limited per IP. `registerRPIDLocked` builds the origin from an existing origin's scheme and port (`originForHost`).

### 3a. First-credential bootstrap takeover (HIGH)
`beginRegistration`/`finishRegistration` both require `isAuthorised` (valid session OR valid setup/invite token) (`handlers.go:136-143, 170-173, 335-350`); the comment at `:136-139` explicitly warns against "first unauthenticated request wins". Phase 2 must keep this:
- Register on the proxy origin only with an existing session (the token-login session), never with an open setup window. Do not add a "no credentials yet, allow" branch.
- `status` returns `setup_active`; if Phase 2 reuses the setup manager, any holder of a setup URL (printed to the console, possibly in logs) could register a passkey bound to the proxy origin. Prefer the session gate only for proxy-origin registration.
- Passkey registration gate is session-or-token, so a token-login cookie (12h) becomes a durable credential. That is the intended upgrade, but call out in the ADR that compromising one 12h session yields persistent access; require a recent-login freshness check or a re-mint of a code, and show a confirmation naming the origin.
- Registration success calls `setAuthCookie` with `Secure`/`Strict` (`handlers.go:212`); `Strict` cookies are not sent on top-level cross-site navigation, so arriving at the UI via a link from chat will look signed out until reload. Verify the passkey session cookie works with the proxy's own redirect hops (the proxy does a sign-in redirect first). INFERRED.

### 3b. RP ID versus the page origin
- The RP ID must be the page's effective domain or a registrable-domain suffix of it, and must not be a public suffix. The browser rejects otherwise with `SecurityError`; the server cannot detect it, so the failure shows as an opaque client error. Phase 2 should catch `SecurityError`/`NotAllowedError` and show a specific message.
- If the proxy domain is on the Public Suffix List (many dev-workspace domains are, to isolate tenants), the RP ID must be the full host `<port>--main--...`, not a parent. `webauthnForHost` already sets RP ID = full hostname for dynamic registrations, which is the safe choice. Do not "improve" this to a parent domain.
- Each forwarded host is a distinct RP ID, so the passkey is scoped to the one workspace/port host. If the workspace name or port-host changes, credentials stop working silently. Document it and keep token login as the fallback.

### 3c. Origin validation versus the forwarded Host
- Behind the proxy the server sees `Host: <proxy host>` only if the proxy forwards it (HostGuard's trusted-proxy rules decide). go-webauthn compares the browser-sent `clientDataJSON.origin` against `RPOrigins` with exact match (comment at `webauthn.go:137-141`). `originForHost` derives scheme/port from an *existing* origin. If the existing origins are `https://x:8444` (remote-access) the derived proxy origin would be `https://<proxy>:8444`, wrong (the browser sends `https://<proxy>` with no port). Likely failure: ceremony verification error `origin mismatch`. UNVERIFIED; needs a unit test with a proxy-shaped origin (no port, https).
- When no passkey subsystem exists on the local listener (`h.wa == nil`, requirement 1), there is no `Handler` to host the ceremonies; constructing one just for the proxy host means choosing its allowed origin from configuration (`STAPLER_SQUAD_TRUSTED_PROXY_HOSTS` entries), never from the request's `Host`/`X-Forwarded-Host`. Otherwise a request that spoofs `Host` could add an RP ID (the existing `hostnameValidator` + rate limit guards this on LAN; the proxy case needs an explicit allow-list instead of DNS ownership).
- Dynamic registration is add-only and unbounded in memory aside from the negative cache and IP limiter. With the proxy host allow-listed this is not an issue; do not enable dynamic registration for the proxy listener.

### 3d. Credential settings
- Request a discoverable (resident) credential and `userVerification: preferred` or `required` so one-tap sign-in works without typing a username (single user, so the user handle is fixed). Attestation `none`: no reason to collect attestation for a personal tool (avoids privacy prompts on some platforms).
- Platform vs cross-platform authenticator: do not restrict `authenticatorAttachment`; phone and desktop both need to work.
- Check what `BeginRegistration` currently passes before changing it; `/auth/*` passkey options are shared with `:8444` and must not regress. UNVERIFIED (options not read).

### 3e. Revocation lockout
- `revokeCredential` revokes **all sessions** when the last credential is removed (`handlers.go:483-514`). In token mode the user can always re-mint a code via `work ssh`, so lockout is recoverable, but the UI must say so. The account page already warns (per requirements brief); confirm the warning also covers the proxy case.
- Revoking one passkey should not invalidate the token-login session of the person doing it (it does not, unless it is the last).
- Deleting a credential bound to the proxy origin should not delete credentials for `:8444`; credentials are per RP ID, so list them with their origin and do not show a bare count.

## 4. Redirect loop and flash risk

Evidence (VERIFIED): `web-app/src/lib/contexts/AuthContext.tsx:53-55` sets `authEnabled: false` on any fetch error. `login/page.tsx:22-29` does `router.replace("/")` when `!authEnabled || authenticated`. So a transient `/auth/status` failure (proxy hiccup, 502, the proxy's own sign-in redirect returning HTML so `res.json()` throws) makes the login page bounce to `/` as if auth were off. In the app shell, the API calls then 401 and (per the requirements) the page redirects to login, which fetches status again: a loop when status flaps.

Design against:
- Treat a failed status fetch as `unknown`, not `disabled`. Add a tri-state (`loading | error | ready`) and show a retry on the login/shell rather than redirecting. Fail closed on the protected shell for `require_local_auth`, but never navigate on `error`.
- One-way redirect rule: only the login page may redirect to `/` (when authenticated), and only the 401 handler may redirect to `/login`. Add a `?reason=expired` marker and a single-redirect guard (sessionStorage flag) so that a 401 on the login page's own calls never re-triggers a redirect.
- Do not redirect on 401 from `/auth/*` calls themselves.
- Static export or SSR: initial state is `authEnabled:false, loading:true` (`AuthContext.tsx:35-36`), so the first paint is the "open" shell for token/passkey modes until status returns. Render a neutral skeleton while `loading`; do not render the Header sign-in indicator or the login form until status is known. Otherwise the passkey form flashes then swaps to the token instructions (the exact dead end this project removes).
- The proxy's own sign-in HTML on a 302 hop will break `fetch().json()`; check `content-type` before parsing and treat HTML as `error`.
- Multi-tab: a status refresh in tab A after logout in tab B hits the login page; with the guard above this settles after one hop.

## 5. Test pitfalls

- E2E servers run `--test-mode` (`tests/e2e/helpers/test-server.ts:178`) with auth off, so the auth UI is never rendered there; a new spec asserting the indicator would silently pass or skip. Cover with: Go integration tests (`httptest` with `LocalLogin`, `SessionManager`, injected `now` field exists at `localtoken.go:52`, use it for expiry) and Jest component tests with a mocked `useAuth`. If an e2e is wanted, add a server-pool variant that sets `require_local_auth` and a trusted host; do not hand-start a server. Real-proxy verification stays manual (owner's browser).
- Jest: the many existing suites mock `AuthContext` (`Header.test.tsx`, `BottomNav.test.tsx`, `account/__tests__/page.test.tsx`, `ConfigPageContent.test.tsx`, `pathname-characterisation.test.tsx`). Adding required fields to the context value breaks their mock shapes at type-check time or yields `undefined` crashes at runtime (`method`, `expiresAt`). Make new fields optional with safe defaults, and update a shared mock helper rather than each file.
- Countdown flakiness: `setInterval` countdowns need `jest.useFakeTimers()` and a pinned system time (`jest.setSystemTime`); never assert exact text under real timers. Assert on the threshold transitions (warn at N minutes, expired at 0) by advancing timers. Do not use `waitForTimeout` in any e2e (project rule).
- Parallel safety: Go tests use `t.Parallel()`; `LocalLogin` takes injected `now`, and `SessionManager` should be built on a temp path (check `NewSessionManager(sessionsPath)` with an empty path avoids disk I/O). Avoid `t.Setenv` for the proxy hosts.
- Cookie assertions: test `Set-Cookie` attributes via `httptest.ResponseRecorder` for both `r.TLS == nil` and the forwarded-HTTPS case, and that logout clears with the same Path and returns 200 with no cookie.
- Counter tests: assert `auth_login_total{method,result}` has bounded labels; `result` must not include free-text error strings.

## 6. Copyable command pitfalls

- **Unknown workspace name.** The server does not know the workspace/proxy host name. A hard-coded `work ssh <name>` in the page would be wrong. Options: (a) the page shows a template using `window.location.host` to build the ssh target only when it matches a known pattern, else a placeholder `<workspace>` the user edits, with the placeholder visibly highlighted so it is not copy-run as-is; (b) config-driven template (`ui_url`-style setting, cf. `STAPLER_SQUAD_PUBLIC_URL`). Never guess; a wrong host silently runs against the wrong workspace or fails with an unhelpful error. Answers open question 5: static text + page-derived origin, with an optional config template.
- **Do not embed secrets in the command.** The Bearer token must be read on the remote side from its file/env, not pasted from the page. The page cannot know it and must not. The minted code should be printed by the command, not generated by the page: there is no unauthenticated mint endpoint (`mintCode` requires `Bearer` token, `localtoken.go:86-91`), and adding one would defeat the design.
- **Shell history and logs.** The code is a URL query param (`GET /auth/local-login?code=...`): it lands in browser history, proxy access logs, and the server's request log. Mitigate: single-use + 60s TTL already bound it (`localtoken.go:14, 125`, deleted even on failure); ensure the request logger redacts the `code` query value (check the logging middleware; UNVERIFIED) and that metrics never carry it. Prefer the command printing a link the user opens, not a command that echoes the code into shared tmux scrollback. Add `Referrer-Policy: no-referrer` on the exchange redirect response (it already sets `Cache-Control: no-store`).
- **Shell quoting.** The command is shown inside a `<code>` block and copied; quote `$()` and URLs with single quotes so `&` and `?` do not break; avoid copying a trailing newline that auto-executes in some terminals (use a one-line command with no trailing newline in the clipboard string). Verify on zsh, bash and Windows terminals if the owner uses them.
- **TTL race.** The code expires 60s after mint. A flow where the user copies the command, runs it, then switches back and pastes the link usually fits, but phone users (copy the link via chat) may exceed it. The error page for a bad/expired code should say "run the command again" and link to the login page; do not make the expired state look like a security alert. Never extend the TTL to fix UX.
- **Spam surface.** `maxPendingLoginCodes=64` returns 429 when full (`localtoken.go:104`); a loop script could lock out minting for 60s. Not reachable without the Bearer token, so acceptable, but do not expose mint to the cookie-authenticated browser UI "Generate code" button without rate limiting.

## Explicit design decisions recommended

1. Status extras only for authenticated callers; `Cache-Control: no-store`; return `expires_in_seconds` and `expires_at`.
2. `POST /auth/logout` on the local routes: revoke server-side, idempotent, shared cookie builder, Origin check against the trusted request host.
3. Tri-state auth status in the UI; never treat fetch failure as auth disabled; single-hop redirect guard.
4. Phase 2 behind a flag, session-gated registration only, RP origin from the configured trusted-proxy allow-list, unit test with an https, port-less origin.
5. Command text built client-side from the page origin with a visible placeholder; no secrets on the page.
