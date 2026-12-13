# Architecture research: proxied-ui-auth

Scope: auth-listener map, where the `method`/`expires_at` status extension and logout belong, Phase 2 WebAuthn feasibility, hotspot dispositions, Event-Command-Policy table. Confidence labels: VERIFIED = file opened or command run this session; INFERRED = reasoned from verified code; UNVERIFIED = depends on PR #1826, which is not in this branch (`grep TRUSTED_PROXY_HOSTS` over `*.go` returns nothing; `AllowedHosts` is wired only to `s.GetHostnames`, `server/server.go:2161`).

Prior analysis built on (not re-derived): `project_plans/web-device-registration/decisions/ADR-001-invite-manager-separation.md:9-30` (a one-time token manager is kept separate from `SetupManager` so `setup_active` keeps its meaning; the same reasoning applies to not overloading `has_credentials`/`setup_active` for token mode), `project_plans/notification-actions-and-agent-messaging/decisions/ADR-004-inline-action-transport-risk-tiers-and-remote-access.md:9,21,27,32` (it predates `require_local_auth`; it records that `:8543` rests on caller location, not identity, and the `:8444` chain's cookie-plus-Origin boundary, with no Host allowlist). `project_plans/isolated-dev-stacks/research/architecture.md:74-75` and `project_plans/sexy-ui/research/architecture.md` auth mentions only cover `authBase()` URL resolution and passkey-management placement, not the server chains. ADR-004's statement that `SetupAuth` has no non-test caller is stale: `setupLocalAuth` now calls it (`local_auth.go:52-53`).

## 1. The two listeners

### :8543 local chain (VERIFIED)

`stampRequest(local) -> HostGuard -> [authMiddleware | LocalWriteGuard] -> mux` (`server/guarded_procedures.go:126-138`), wrapped by `Logging -> CORS -> gzip` (`guarded_procedures.go:142`).

- With `require_local_auth` on, `setupLocalAuth` (`local_auth.go:36-56`) builds `LocalValidator(sessions, token)`, registers `RegisterLocalLoginRoutes(mux, NewLocalLogin(...), withStatusRoute)`, and calls `srv.SetupAuth(middleware.Auth(validator), middleware.AuthRequires(validator))`. `LocalWriteGuard` is installed only when no auth middleware is set (`guarded_procedures.go:128-135`), so it is not in the token-mode chain.
- `HostGuard` runs before auth on every route except `/health` (`hostguard.go:26-58`): Host must be loopback or allow-listed, any `Origin` must be allow-listed or loopback on the same port. It applies to `/auth/*` too, so a proxied sign-in or logout must pass Host and Origin checks. Whether #1826's trusted proxy hosts also feed `AllowedOrigins` (needed for POSTs from `https://<proxy-host>`, since the browser sends `Origin`) is UNVERIFIED; check when #1826 merges.
- `middleware.Auth` exempts `/auth/`, `/login`, `/health`, `/_next/`, `/favicon` by prefix (`middleware/auth.go:54-60`). Everything under `/auth/` is therefore reachable unauthenticated; every handler there must self-authenticate (the code mint does, `localtoken.go:86-91`). A new `POST /auth/logout` needs no auth gate (revoking one's own token is idempotent) but must not leak whether a token was valid.
- Unauthenticated browser navigation gets 302 `/login`; `/api/` and `/actuator/` get 401 JSON (`auth.go:19-29`, `116-118`). The session-expiry UX (post-expiry screen) can hook the 401 path.
- Credential kinds: `authenticatedKind` accepts cookie or Bearer, both via `ValidateAuthSession` (`auth.go:120-135`). `LocalValidator.ValidateAuthSession` accepts the raw local token OR a live session (`localtoken.go:35-40`), so a cookie holding the raw token also validates (no expiry attached).
- Status in token mode: `LocalLogin.status` (`localtoken.go:72-84`) is registered only when `withStatusRoute = !remoteAccessFlag && !cfg.PasskeyEnabled` (`main.go:528`). It hard-codes `auth_enabled=true, has_credentials=false, setup_active=false` and has no passkey routes, so the login page's passkey button 404s or errors. This is the root cause of requirement 1.
- Mint/exchange: `POST /auth/local-login/code` (Bearer local token only, 64-code cap, 60s TTL) and `GET /auth/local-login?code=` (single use, creates a 12h session via `CreateAuthSessionTTL`, cookie `Lax`, `Secure` only when `r.TLS != nil`, `localtoken.go:116-147`).

### :8444 remote chain (VERIFIED)

`stampRequest(remote) -> Auth(sessions, WithSelfAuthenticatedPaths) -> mux`, no HostGuard, no ProbeGuard (`server/server.go:2108-2124`, `main.go:1717`). Routes are registered by `RegisterRoutes` on the SHARED mux (`handlers.go:40-49`, comment at `main.go:1508`: "accessible via both servers"). So when remote access is on, `/auth/status|register|login|logout|credentials` also exist on :8543, served by `httpHandlers`, while the local-login routes are registered with `withStatus=false`.

- `httpHandlers.status` (`handlers.go:93-122`): with `requireLocalAuth` it stops the loopback shortcut and reports `auth_enabled = h.wa != nil || h.requireLocalAuth`.
- `logout` (`handlers.go:273-295`): POST only, `RevokeAuthSession(token)`, clears the cookie with `Secure:true, SameSite=Strict`.
- Passkey cookie: `Strict`, `Secure`, 30-day `AuthTokenTTL` (`session.go:22`, `handlers.go:377-387`). Local-login cookie: `Lax`, conditional `Secure`, 12h.

### Shared vs not shared

| Item | Shared | Evidence |
|---|---|---|
| `SessionManager` (one `auth-sessions.json`) | yes, process singleton | `local_auth.go:17-30`, `main.go:1488` |
| `AuthCookieName = "cs_auth"` | yes | `session.go:28`; `middleware/auth.go:122` hard-codes the literal `"cs_auth"` (drift risk, not a bug today) |
| `AuthValidator` interface | yes; local wraps `SessionManager` plus the raw token | `auth.go:13`, `localtoken.go:24-40` |
| `mux` and `/auth/*` namespace | yes | `Server.Mux()` |
| `CredentialStore` / `Handler` (`h.wa`) / `SetupManager` / `InviteManager` | remote only; constructed in `initRemoteAuth` (`main.go:1478-1520`) | |
| `LocalLogin` code map, `LocalValidator` token | local only | `localtoken.go:46-58` |
| Cookie attributes, TTL, status payload, logout | duplicated, divergent | above |
| HostGuard | local only | `server.go:2101` |

Consistency requirement (VERIFIED from code, INFERRED as a rule): any session created on one listener is valid on the other, since both validate against the same manager. Logout on one listener must revoke in the shared manager (it does, via `RevokeAuthSession`), and any new per-session metadata must live in `authSession` so both status handlers can read it.

## 2. Where `method`, `expires_at` and logout belong

Principle: one source of truth for "what is this session", one cookie helper, two thin HTTP surfaces.

1. **Session metadata in the `SessionManager`.** Add `Method string` (`"local_code"` / `"passkey"`, `json:",omitempty"`; legacy rows load as `""` and report as `"unknown"` or `"passkey"`) to `authSession` (`session.go:59-63`, persisted, additive JSON). Add `CreateAuthSessionTTL(ttl, method)` or a sibling `CreateAuthSessionFor(method, ttl)` (callers: `localtoken.go:131`, `webauthn.go:253,305` via `CreateAuthSession`) and a read accessor `SessionInfo(token) (SessionInfo{Method, CreatedAt, ExpiresAt}, bool)` that takes the same lock as `ValidateAuthSession`. `ExpiresAt` and `CreatedAt` already exist, so no new field is needed for expiry.
2. **One status builder.** Put `sessionStatusFields(sm, validator, r)` in `server/auth` returning `authenticated`, `method`, `expires_at` (RFC 3339), `expires_in_seconds`; call it from both `LocalLogin.status` and `httpHandlers.status`. Doing it only in `LocalLogin.status` leaves the remote-access-plus-token case (where `httpHandlers.status` owns `/auth/status`, `main.go:528` flag is false) without the fields. A raw-token cookie has no `ExpiresAt`: report `method:"token"` and omit expiry (null).
   - Answers open question on expiry representation: send BOTH `expires_at` and `expires_in_seconds` (and optionally a `server_time`); the UI counts down from `expires_in_seconds` anchored to its own monotonic clock at fetch time, which is immune to browser/server clock skew, and uses `expires_at` only for display.
3. **Mode detection without breaking the passkey contract.** Keep the four existing keys unchanged. Add an additive `login_methods` array (`["local_code"]`, `["passkey"]`, or both) computed from what is actually mounted (`h.wa != nil` -> passkey; `LocalLogin` present -> local_code). The login page must key off `login_methods`, not `has_credentials` (which is `false` in token mode and is exactly what triggers the dead-end "Register Passkey" button). This mirrors ADR-001's lesson: do not reuse existing booleans for a new meaning.
4. **One logout core, two routes.** Extract `revokeAndClearCookie(w, r, sm, secure bool)` (revoke the token from `getAuthToken`, then expire the cookie). `httpHandlers.logout` calls it unchanged in behavior. Register `POST /auth/logout` in `RegisterLocalLoginRoutes` under the same `withStatus` flag, so there is never a double registration with `RegisterRoutes`' `/auth/logout` (`handlers.go:45`). It must be a POST (cross-site POSTs do not carry `Lax` cookies; HostGuard also checks `Origin`). Revoke server-side, not just clear the cookie: `RevokeAuthSession` already exists and is the cheap, correct answer to that open question. If the cookie carries the raw local token, only clear the cookie (never touch the token).
   - Cookie-attribute parity: the passkey logout clears with `Secure:true, Strict` while the local cookie was set `Lax`, non-Secure. Clear-with-different-attributes works in Chromium for `localhost` but is browser-dependent; pass `secure` and `SameSite` through the helper so the clearing header mirrors how the cookie was set.
5. **`Secure` flag behind a TLS-terminating proxy.** `r.TLS != nil` is false there (`localtoken.go:142`). Decide it from a trusted-proxy signal: `Secure = r.TLS != nil || (hostIsTrustedProxy(r.Host) && forwarded proto == https)`, using the existing proxy-header helpers in `callerguard.go:246-270` and #1826's trusted host list. Do not trust `X-Forwarded-Proto` from arbitrary hosts. UNVERIFIED until #1826's API is visible.
6. **Counters and logs** (requirements Observability): emit in the new helpers (`auth_login_total{method,result}` in `exchange` and `FinishLogin`, `auth_logout_total` in the logout core, `auth_session_expired_total` in `ValidateAuthSession`'s expiry branch `session.go:203-206` and `removeExpired`). That keeps them listener-agnostic with a `listener` label from the stamped request.

Pattern fit: this is a small Service Layer addition inside `server/auth` (session metadata plus status builder), not a new package; the package-layout rules in `CLAUDE.md` (new concept -> new package) do not apply to additive methods on an existing cohesive package.

## 3. Phase 2: passkey registered on the proxy origin

### How `h.wa` is constructed (VERIFIED)

`serverauth.NewHandler(rpIDs, origins, store, sessions, hostnameValidator)` (`webauthn.go:48-79`) builds one `webauthn.WebAuthn` per RPID, each with ALL `origins` as `RPOrigins`. `webauthnForHost(r)` picks the instance by `r.Host` (port stripped) via `hostnameMatchesRPID` (`webauthn.go:93-132`). Unknown hosts either fail or, when `hostnameValidator` is set, are registered dynamically after `verifyHostnameOwnership` (forward-DNS check, `main.go:1408-1427`) and a per-IP rate limit. `registerRPIDLocked` derives the new origin from `origins[0]`'s scheme and PORT (`originForHost`, `webauthn.go:136-207`).

### Can a second RP/origin set coexist on :8543? Yes, with two required changes (INFERRED from the above; not run)

- go-webauthn verifies the ceremony against the `origin` string inside `clientDataJSON` and the `rpIdHash`, not against the HTTP request's scheme or listener. A page at `https://<proxy-host>` produces origin `https://<proxy-host>` and RP ID `<proxy-host>` regardless of the server seeing `http://localhost`. So "the server sees http://localhost" is not the obstacle; the only server-side inputs that matter are (a) which `WebAuthn` instance is selected and (b) that instance's `RPID` and `RPOrigins`.
- Instance selection already works if the proxy preserves `Host` (the premise of HostGuard allow-listing trusted hosts, same `r.Host` used at `hostguard.go:40`). If a proxy rewrites Host, `webauthnForHost` fails closed ("no valid rpID") and Phase 2 cannot work without trusting `X-Forwarded-Host`, which we should not do. Treat "proxy preserves Host" as a documented prerequisite to be confirmed on the real proxy (UNVERIFIED).
- Required change A: do NOT use the dynamic path. `verifyHostnameOwnership` will not resolve a proxy name to a local IP, and `originForHost` would stamp the LAN listener's port (`:8444`) onto the proxy origin. Add an explicit `Handler.RegisterOrigin(rpID, origin string)` (or construct a second `Handler` seeded with RP IDs from the trusted proxy host list and origins `https://<host>` with no port), fed by the same config/env that #1826 introduces. Registration is then owner-controlled configuration, not request-driven.
- Required change B: expose registration and login routes on the local listener, gated. Option 1 (recommended): reuse `RegisterRoutes`' `httpHandlers` (`handlers.go:126-270`) with a new `RouteOption` (e.g. `SessionOnlyRegistration()`), so `beginRegistration`/`finishRegistration` use `isAuthorisedBySession` (`handlers.go:355`) instead of `isAuthorised` (`handlers.go:335`, which also accepts setup/invite tokens). This avoids duplicating the passkey handler logic and removes the setup-token bootstrap path from the proxied surface (a stranger behind the proxy must never be able to bootstrap an account with a printed token; in token mode there is no `SetupManager` to print one, but pass a no-op one). Option 2 (a parallel handler set inside `LocalLogin`) duplicates ~150 lines and diverges; reject.
- Credential store: `passkeys.json` entries carry no origin, but authenticators scope credentials by RP ID, so a credential created for `<proxy-host>` fails `rpIdHash` verification when used against the LAN RPID instance and vice versa. `BeginLogin` builds the user from all credentials (`webauthn.go:268`, `newLocalUser`), so `allowCredentials` will list credentials from other RP IDs; harmless for correctness (browsers ignore non-matching ones) but a UX wart to measure. Recommend adding `rp_id` to `storedCredential` (additive) so the credentials list UI can show which origin each belongs to and `BeginLogin` can filter by instance. The store is single-user; no schema versioning is needed beyond `omitempty`.
- Session TTL: a proxied passkey login currently yields the 30-day `CreateAuthSession()` session (`webauthn.go:253,305`), longer than the 12h local-code session. Make the TTL a per-method policy (decision for the plan: passkey on proxy origin should use a shorter TTL, since the proxy origin shares the cookie jar with other apps on that host, the same reason `localLoginSessionTTL` is short, `localtoken.go:15-17`).
- Cookie scope: the passkey cookie is `Secure; SameSite=Strict`, which works on `https://<proxy-host>` but needs the same trusted-proxy `Secure` decision as section 2.5 so it is not set `Secure` on the plain-HTTP loopback leg if the proxy header is absent.
- Not infeasible. Blockers that would make it infeasible: the proxy rewriting `Host`, a proxy origin on a public suffix or IP (no valid RP ID), or `Origin` rejected by `HostGuard` (needs #1826 to allow-list the proxy origin). All three are checkable on the real proxy origin (UNVERIFIED; matches requirements "verification through the real proxy cannot be automated").
- Flag: `passkey_proxy_enabled` (default off), per requirements Risk Control; gates both the extra routes and the `RegisterOrigin` seeding. No fork of go-webauthn is needed.

## 4. Hotspot dispositions

Churn from `git log --since='90 days ago'`; sizes from `wc -l` (VERIFIED).

| Touched file | Size / 90d commits | Disposition |
|---|---|---|
| `main.go` (`setupLocalAuth` is in `local_auth.go`, but the call site and `initRemoteAuth` are here) | 1997 lines / 36 | **Isolate via seam.** Put all new wiring in `local_auth.go` and `server/auth`; touch `main.go` only to pass an option/flag through the existing `setupLocalAuth(...)` and `RequireLocalAuth(...)` calls (`main.go:528`, `1509`). Refactoring a 2k-line `main.go` is out of proportion to this change. |
| `server/server.go` | 2413 lines / 101 | **Extend as-is, minimally** (or not at all). No change expected beyond possibly feeding trusted-proxy origins to `AllowedOrigins`, which belongs to #1826. Do not add auth logic here. |
| `server/auth/session.go` | 280 / 2 | **Extend as-is.** Additive field and accessor; small, cohesive, low churn. |
| `server/auth/localtoken.go` | 164 / 1 | **Extend as-is.** Add logout route and swap `status` for the shared builder. |
| `server/auth/handlers.go` | 528 / 2 | **Refactor-first, narrowly.** Extract `revokeAndClearCookie` and the status builder before adding behavior, so both listeners call one implementation; do this as a behavior-preserving commit with the existing passkey tests (`webauthn_test.go`, handler tests) green, then add features. Avoid broader reshaping. |
| `server/auth/webauthn.go` | 312 / 1 | **Extend as-is** for `RegisterOrigin`; the multi-RPID design already anticipates growth (`registerRPIDLocked`). |
| `server/middleware/auth.go` | 194 / 8 | **Extend as-is**, or leave untouched. Optionally replace the literal `"cs_auth"` (`auth.go:122`) with `auth.AuthCookieName`, but note `middleware` must not import `server/auth` if that creates a cycle (check before doing). |
| `web-app/.../login/page.tsx` (138) and `Header.tsx` (194) | 2 / 4 | **Extend as-is.** New indicator and mode-aware panel as new components imported by them (`web-app/src/lib/auth/passkey.ts` already centralizes the `/auth/*` fetches, `passkey.ts:19-121`); route all navigation through `@/lib/nav`. |

## 5. Event-Command-Policy table (sign-in / sign-out / expiry / registration)

Grammar: Event (past tense, orange) <- Command (blue) <- Actor; Policy = "whenever Event then Command".

| # | Event | Command that causes it | Actor | Policy triggered (whenever Event, then ...) | Notes |
|---|---|---|---|---|---|
| 1 | SignInCodeMinted | `MintSignInCode` (POST `/auth/local-login/code`, Bearer local token) | Owner via CLI | none; code expires after 60s | log `auth_code_mint` with listener, no code value |
| 2 | SignInCodeRejected | `ExchangeCode` with unknown, used or expired code | Browser | Login page shows "link expired, mint a new one" with the copyable command | counter `auth_login_total{method=local_code,result=fail}` |
| 3 | SessionStarted(method=local_code) | `ExchangeCode` | Browser | Set cookie (`Secure` per trusted-proxy rule); redirect to `safeNextPath`; header indicator fetches status | counter `...result=ok`; 12h TTL |
| 4 | SessionStarted(method=passkey) | `FinishLogin` / `FinishRegistration` | Browser | Same cookie and status refresh; TTL per method policy | Phase 2 and `:8444` |
| 5 | SessionStatusObserved | `GET /auth/status` | UI (on load, then every >=30s) | Update header countdown; if `expires_in_seconds` below warning threshold, show "expires soon" with re-sign-in action | single cheap request; no extra polling |
| 6 | SessionExpiringSoon | UI timer crossing threshold (client-derived) | UI | Show banner offering re-sign-in command; do not auto-redirect | based on `expires_in_seconds` anchored locally, not wall clock |
| 7 | SessionExpired | `ValidateAuthSession` finds `now > ExpiresAt` (also `removeExpired`) | Server | Next `/api/*` returns 401; next navigation 302 `/login`; UI on 401 or failed status shows the re-sign-in screen with the command | counter `auth_session_expired_total`; info log, no token |
| 8 | SessionRevoked | `Logout` (POST `/auth/logout`) | Owner in browser | Clear cookie; navigate to `/login`; other tabs learn on next status poll or `BroadcastChannel` | counter `auth_logout_total`; revocation is server-side, shared by both listeners |
| 9 | SessionsAllRevoked | `RevokeAllSessions` (existing, no route today) | Operator | none planned | out of scope; mention only so it is not reintroduced ad hoc |
| 10 | PasskeyRegistrationBegun | `BeginRegistration` (session-only gate) | Signed-in owner on proxy origin | Server stores ceremony (5 min TTL); UI invokes `navigator.credentials.create` | requires `passkey_proxy_enabled` and `RegisterOrigin` seeding |
| 11 | PasskeyRegistered(rp_id=proxy host) | `FinishRegistration` | Browser | Persist credential with `rp_id`; do NOT mint a replacement session (user is already signed in); show "passkey added, next time tap to sign in" | today `FinishRegistration` returns a session; the proxied path should reuse the existing one |
| 12 | PasskeyRegistrationRejected | `FinishRegistration` fails origin or RP ID verification | Server | Log reason at warn (no secrets); UI shows a specific "this origin is not enabled for passkeys" message | the real-proxy check surfaces here |
| 13 | PasskeyLoginFailed | `FinishLogin` fails | Browser | UI falls back to the one-time-code instructions | always keep the code path as recovery |
| 14 | LoginPageViewedUnauthenticated | Navigation to `/login` | Visitor | Read `login_methods`; render only mechanisms that exist (code instructions for `local_code`, passkey button only for `passkey`) | removes requirement 1's dead end |

## Risks and unresolved items

- #1826 is not in this branch: Host/Origin allow-listing for the proxy origin, the trusted proxy host list API and the `Secure` decision are UNVERIFIED until it merges. Re-run section 1 and 2.5 checks against it.
- Whether the proxy preserves `Host` is UNVERIFIED and gates Phase 2 entirely.
- Multi-tab sync: `BroadcastChannel` is a UI-only nicety; the server-side design above does not depend on it.
- `LocalValidator` accepts the raw token as a cookie value: status for that case has no expiry. Either document it or stop the cookie path from accepting the raw token (a behavior change; out of scope unless owner asks).
