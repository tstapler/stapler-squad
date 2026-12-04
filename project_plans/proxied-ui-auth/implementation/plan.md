# Implementation Plan: proxied-ui-auth

**Feature**: A signed-in indicator, sign-out, expiry handling and a working login page for the UI served through a trusted reverse proxy with `require_local_auth` on (token mode); then passkeys registered on the proxy origin.
**Date**: 2026-11-25
**Status**: Ready for implementation (repaired four times: architecture and adversarial review, Phase 4 validation and pre-mortem, then the Phase 4 triad review, 2026-11-25; see "Review dispositions" at the end)
**ADRs**: ADR-001 (session method and status contract), ADR-002 (local logout, cookie policy, `Secure`), ADR-003 (client auth state and expiry UX), ADR-004 (passkeys on the proxy origin), ADR-005 (token-mode e2e coverage), ADR-006 (sign-in command and `next` hardening), all in `project_plans/proxied-ui-auth/decisions/`

Evidence labels: VERIFIED = opened or run this session; INFERRED = reasoned from code. Code references below are at `origin/main`, which this branch must be based on (Story 0.1.1).

---

## Creative pass (alternatives considered)

| Approach | Key strength | Key weakness |
|---|---|---|
| A. Server-contract-first: persist `method` on sessions, one shared status decorator, local logout, then a client that consumes `login_methods`/expiry | Fixes the root cause (login page infers mode from `has_credentials`) once for both listeners; additive JSON | More files touched than a UI-only patch |
| B. UI-only: detect token mode client-side (probe `/auth/local-login/code` or infer from `!has_credentials`), compute expiry from a fixed 12h assumption | No server change, fastest | Guesses mode and expiry; wrong for passkey first-run and for the remote-access-plus-token listener combination; cannot sign out |
| C. Replace the cookie session with a signed-JWT cookie carrying `method` and `exp` | No session lookup to read expiry | Loses server-side revoke (logout would not invalidate a stolen cookie); new crypto surface; migrates every live session |

Chosen: A. B is rejected because the status response is the only place the true mode and expiry live; C is rejected because server-side revoke is a requirement (ADR-002).

Research claims confirmed or changed during planning and review:
- Confirmed: `method` on `authSession`, `SessionInfo` accessor, additive `login_methods`, both `expires_at` and `expires_in_seconds` for authenticated callers only, POST logout behind `withStatus`, tri-state client auth, `next=` on both redirects, header chip plus BottomNav row, flag `passkey_proxy_enabled`.
- Changed: PR #1826 is already merged (`gh pr view 1826`: state MERGED; `git grep TRUSTED_PROXY_HOSTS origin/main` finds `server/trusted_proxy_hosts.go`). On this branch `git log --oneline origin/main..HEAD | wc -l` prints 0 and `git rev-list --count HEAD..origin/main` prints 498, so Story 0.1.1 is a fast-forward, not a rebase, and there is no conflict-resolution step.
- Changed (review): the "one status builder" only decorates the response. The four base keys stay per-handler (ADR-001 decision 3). The shared object is a typed `SessionStatus` struct, not an "ordered map".
- Changed (review): the trusted-host predicate is injected for layering, not because of an import cycle (none exists today), and no exported accessor existed, so Task 1.1.0b adds one. The HostGuard file is `server/middleware/hostguard.go`.
- Changed (review): Phase 2 session-only registration is a per-request gate keyed on the stamped listener, not a mount-time option, and the token-only topology gets its passkey stack built (ADR-004 decisions 3 and 4).
- Changed (review): the copyable command is built from allowlists and never carries `next` (ADR-006); `?code=` redaction targets otelhttp span attributes, not `middleware.Logging`.
- Changed (repair 2): in the token-only topology the status and logout routes have exactly one owner. `setupLocalAuth` ANDs its `withStatusRoute` argument with `!passkeyProxyFlag`, so with the flag on `LocalLogin` registers neither `GET /auth/status` nor `POST /auth/logout` and `httpHandlers` owns both (VERIFIED on `origin/main`: `RegisterLocalLoginRoutes` registers the method-specific `GET /auth/status` only under `withStatus`, `RegisterRoutes` registers method-less `/auth/status` and `/auth/logout`; Go's mux lets the method pattern shadow the method-less one without panicking, which is how the first draft would have hidden the passkey handlers).
- Changed (repair 2): the shared `RegisterRoutes` call in `initRemoteAuth` (`main.go:1497`) takes its options from one `remoteRouteOptions()` helper in `local_auth.go`; `main.go` changes by exactly that call-site line.
- Changed (repair 2): proxy RP IDs match exactly (no `.`-suffix match), the Phase 2 gate reads every `cs_auth` cookie and drops `setup_token` handling before `Consume` on non-`remote` requests, and the logout socket-close hook exists (Task 1.2.1c, wave 2) before its first user (Task 1.2.2b, wave 4).
- New: `auth_session_expired_total` is counted where the manager removes an expired entry (`ValidateAuthSession` expiry branch and `removeExpired`), because those paths already delete the row; counting 401s cannot tell expired from absent.
- New: the one-time-link command can be built entirely from repo facts: `pkg/localtoken` writes a `0600` header file at `<configDir>/auth/local-api-token.header` for `curl -H @file`, and `POST /auth/local-login/code` returns `{"code": ...}` (`server/auth/localtoken.go`). The page builds the command; no unauthenticated mint endpoint is added.
- Changed (repair 3, Phase 4): the token header path in the command is no longer hard-coded. `/auth/status` carries a non-secret, home-relative `local_token_header_hint` derived from `localtoken.Path(config.GetConfigDir())` (ADR-001 decision 8, Task 1.1.3d), so instance and workspace modes work. The logout Origin check uses the server's allowed-origin set, not `r.Host` (ADR-002 decision 4). The 401 redirect guard is module state, not `sessionStorage` (ADR-003 decision 3). PR A is a stack of three (A1, A2, A3). Phase 1 gains a real-proxy checklist as a PR B merge gate (Task 1.4.3c) and Phase 2 an early owner probe (Task 2.1.1b).
- Changed (repair 4, triad iteration 1): PR B is a stack of three (B1 client state, B2 login/header/banner, B3 e2e and docs), merged in order only after the owner's checklist result is recorded. The phone sign-in path is a paste-the-link field (Task 1.3.1a/b, `PastedSignInLink`); the chip menu is a disclosure popover, not `role=menu`; Task 1.1.0b is sized M; Task 1.3.4c is sized M and owns the cross-surface tests (live regions, dead ends, token contrast); the owner checklist (Task 1.4.3c) has eight checks including a screen-reader pass, a phone/320px pass and the ADR-005 fallback walk-through.

---

## Domain Glossary

| Term | Definition | Notes |
|---|---|---|
| `AuthSession` | A server-side login record (`Token`, `CreatedAt`, `ExpiresAt`, `Method`) held by `SessionManager` and referenced by the `cs_auth` cookie | Go struct `authSession`; additive `Method` |
| `SessionMethod` | The **stored** way a session was created: `local_code` or `passkey`; a missing or unknown string loads as the legacy zero value | Go string newtype; the only type `CreateAuthSessionTTL` accepts |
| `AuthMethod` | The **derived** status value: `local_code`, `passkey`, `token` (raw local token in a cookie, never stored), `unknown` (legacy row) | Computed from `SessionMethod` plus raw-token detection; TS string-literal union with the same wire strings |
| `SessionInfo` | Read-only view of an `AuthSession`: `Method`, `CreatedAt`, `ExpiresAt` | Returned by `SessionManager.SessionInfo(token)` |
| `SessionStatus` | The `/auth/status` response: typed struct, existing four keys plus `login_methods`, optional `local_token_header_hint`, and for cookie-authenticated callers `method`, `expires_at`, `expires_in_seconds` | Built by a decorator shared by both handlers; base keys stay per-handler |
| `Authenticator` | Narrow consumer-side interface `Authenticate(token) (AuthInfo, bool)`, where `AuthInfo{Method AuthMethod, ExpiresAt, HasExpiry}` (a raw local token cannot be a stored `SessionMethod`) | Implemented by `LocalValidator` and `SessionManager` |
| `LoginMethod` | A way to sign in that the shared mux actually mounts: `local_code` or `passkey` | `login_methods` is an array; absent means legacy passkey; not per-listener |
| `SignInCode` | Single-use code with a 60s TTL minted by `POST /auth/local-login/code`, exchanged at `GET /auth/local-login?code=` | Never logged, never a metric label, never a span attribute |
| `LocalLogin` | Server handler set for code mint, exchange, status and (new) logout in token mode | `server/auth/localtoken.go` |
| `LocalValidator` | `AuthValidator` that accepts the raw local token or a live session | Raw-token cookie reports `method:"token"`, no expiry |
| `TrustedProxyHost` | Hostname from `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS` that a same-box proxy forwards to the loopback listener | From PR #1826; reached via new `Server.IsTrustedProxyHost`, injected as `func(string) bool` |
| `ListenerResolver` | Injected `func(*http.Request) string` returning `local`, `remote` or `unknown` from the request stamp | Supplied by `local_auth.go`; `server/auth` does not import `access`; handed to handlers by `WithListener(ListenerResolver)` (a `RouteOption`) and `WithLoginListener(ListenerResolver)` (a `LocalLoginOption`) |
| `remoteRouteOptions` | Helper in `local_auth.go` returning the `[]serverauth.RouteOption` (listener resolver, trusted-host predicate, metrics, cookie policy, optional gate) for the single shared `RegisterRoutes` call | The `main.go:1497` call site becomes `RegisterRoutes(..., remoteRouteOptions(srv, requireLocalAuth)...)` |
| `CookiePolicy` | `LocalCode`, `PasskeyRemote`, `PasskeyProxy`: picks `Secure` rule and `SameSite` for set and clear | ADR-002 table |
| `SessionCookieAttrs` | Name, Path, `HttpOnly`, `Secure`, `SameSite`, `MaxAge` used both to set and to clear the cookie | One builder, driven by `CookiePolicy` |
| `revokeAndClearCookie` | Helper that revokes every presented `cs_auth` value server-side and clears the host-only cookie with matching attributes | Used by both logout routes |
| `NextPath` | Same-origin relative path to return to after sign-in | `safeNextPath` (server, client mirror), ADR-006 rules; browser URLs only |
| `authMetrics` | Struct of OTel instruments built by `newAuthMetrics(meter)` and injected | No package-level globals (`gochecknoglobals`) |
| `AuthLoadState` | Client status-fetch state: `loading`, `error`, `ready` | Nothing navigates on `error` |
| `AuthState` | React context value: existing fields plus optional `loadState`, `errorKind`, `method`, `expiresInSeconds`, `loginMethods`, `refreshIntervalMs` | New fields optional with defaults |
| `SessionClock` | Client hook returning remaining seconds, anchored to `performance.now()` at status receipt, recomputed on `visibilitychange`/`pageshow` | Immune to browser/server clock skew |
| `ExpiryWarning` | Level derived from remaining time: `none`, `soon` (10 min), `imminent` (2 min), `expired` | Minute-granular text; announced at threshold changes only |
| `SignInCommand` | Copyable one-liner built client-side from an allowlisted origin, allowlisted workspace label and allowlisted `HeaderPathHint`; contains no secret and never `next`; the whole remote command is quoted once and the unreplaced placeholder is the bare, metacharacter-free word `WORKSPACE_NAME` (fails safely if pasted) | ADR-006 |
| `WorkspaceLabel` | User-edited workspace name, `^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$` (alphanumeric first character), remembered in `localStorage` | Per-browser, not a credential |
| `HeaderPathHint` | Non-secret path of the local token header file relative to `$HOME` (`localtoken.Path(config.GetConfigDir())` minus the home prefix), returned on `/auth/status` as `local_token_header_hint` only when `local_code` is a login method and the path is under `$HOME`; allowlisted again client-side before it enters the command | ADR-001 decision 8, ADR-006 decision 1; follows instance and workspace config dirs |
| `AuthIndicator` | Header chip plus a disclosure popover (`aria-expanded`, no `role=menu`) showing method, absolute expiry, Account, Sign out | Mirrored as a row in the BottomNav More sheet |
| `PastedSignInLink` | A link the user pastes into the login page; accepted only if same-origin, path `/auth/local-login`, with a URL-safe `code`; the page navigates to a rebuilt `/auth/local-login?code=<code>`, never to the pasted string | Phone aid for a link printed on another device (an in-app browser has its own cookie jar); parsed by `parseSignInLink`; ADR-006 |
| `SessionExpiredOverlay` | In-place `alertdialog` shown on a 401 or a confirmed clock expiry on an interactive page, keeping React state | Re-auth then does a full reload |
| `ProxyOrigin` | `https://<TrustedProxyHost>` with no port; the WebAuthn origin for Phase 2 | One RP ID per host, the full host |
| `RPID` | WebAuthn relying-party ID; stored on credentials as `rp_id` | Never a parent domain; proxy RP IDs are matched exactly, not by `.`-suffix |
| `SessionOnlyGate` | Per-request check in begin/finish registration: unless the listener resolver says `remote`, require a session found among all presented `cs_auth` cookies and ignore `setup_token` before any `Consume` | Phase 2, ADR-004 decision 3; fails closed |
| `PasskeyProxyFlag` | Feature flag `passkey_proxy_enabled`, default off | Read once at wiring time |

Glossary term count: 32.

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|---|---|---|---|---|
| Status + logout in `server/auth` | Transaction Script with shared helpers (`revokeAndClearCookie`, status decorator over a typed `SessionStatus`) | PoEAA (Fowler) | Domain Model / new package | Two small request handlers; `CLAUDE.md` new-package rule does not apply to additive methods on a cohesive package |
| Session metadata | Extend `SessionManager` (Repository-like store) with `SessionInfo` read accessor and an injectable clock | PoEAA | Parallel metadata map | One lock, one persistence file; both listeners read the same row |
| `SessionMethod` / `AuthMethod` | Two newtypes: stored vs derived; a test enumerates constants | type-driven-design | one type for both | One type permits `CreateAuthSessionTTL(ttl, token)`; `exhaustive` is disabled for `^server/` so no compiler check exists |
| `AuthLoadState` | Sum type (tri-state union) | type-driven-design | `authEnabled:false` on error | Makes "unknown" unrepresentable as "disabled" |
| `ExpiryWarning` | Pure derivation function of remaining seconds | type-driven-design | Stored state with timers | Deterministic, testable with fake timers |
| Cookie set/clear | Single builder (Factory) keyed by `CookiePolicy` | GoF | Two inline `http.Cookie` literals | They already diverged (`Strict` vs `Lax`, `Secure`) |
| Trusted-host predicate | Dependency injection of a function into `server/auth` | Go idiom | Import `server` | Layering: a leaf subpackage must not import its 2400-line parent (no import cycle exists today); depguard rule enforces it |
| Listener identity in `server/auth` | Injected `ListenerResolver` | Go idiom | Import `server/services/access` | Avoids `auth -> access -> middleware -> auth` |
| Phase 2 registration gate | Per-request gate in begin/finish registration | Policy object | Mount-time `RouteOption` | Shared mux; mount-time option affects both listeners and a second mount panics |
| Expiry countdown source | Server `expires_in_seconds` plus monotonic client anchor | - | `expires_at - Date.now()` | Clock skew |
| Login page mode | Key off `login_methods` | - | Infer from `has_credentials` | Root cause of the dead end |
| Metrics | `authMetrics` struct built by `newAuthMetrics(meter)`, injected; default `telemetry.GetMeter()` at the composition seam | Dependency injection | Package-level instrument vars as in `executor/safeexec/safeexec_metrics.go` | `gochecknoglobals` is enabled; globals cannot take a manual-reader meter |
| Shell command | Allowlist then quote | OWASP command-injection guidance | Escape-only | ADR-006 |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|---|---|---|---|
| `main.go` (1997 lines, 36 commits in 90d) | Hotspot; the call site `setupLocalAuth(srv, cfg, !remoteAccessFlag && !cfg.PasskeyEnabled)` (line 516) and `initRemoteAuth` live here | Isolate via seam | All new wiring goes in `local_auth.go` and `server/auth`. `main.go` changes by exactly two lines: the `RegisterRoutes(...)` call at line 1497 becomes `RegisterRoutes(..., remoteRouteOptions(srv, requireLocalAuth)...)` (Task 1.1.4c) and one post-`startRemoteAccess` call to `RegisterOrigin` (Task 2.2.3b); the `setupLocalAuth` call at line 516 is unchanged (the flag is read inside it, Task 2.2.3a) |
| `server/server.go` (2413 lines, 101 commits) | Hotspot | Extend as-is, no change | No auth logic added; proxy `Origin` allow-listing is PR #1826's, VERIFIED (Appendix) |
| `server/trusted_proxy_hosts.go` | `trustedProxyHostList` unexported | Extend as-is | One exported accessor `IsTrustedProxyHost` (Task 1.1.0b) |
| `server/auth/handlers.go` (528 lines) | Two near-duplicate logout/status paths; cookie attrs inline | Refactor-first, narrowly | Extract `revokeAndClearCookie`, cookie builder and status decorator as a behavior-preserving commit (Story 1.1.1) before any new behavior |
| `server/auth/session.go` | Gains `Method`, `SessionInfo`, injectable clock, metrics seam | Extend as-is | Additive; new logic in `status.go`, `cookie.go`, `metrics.go` |
| `server/auth/localtoken.go`, `webauthn.go` | Small, cohesive, low churn | Extend as-is | Additive field/accessor, new route, `RegisterOrigin`, mint-or-reuse session |
| `server/middleware/auth.go` | Hard-coded `"cs_auth"` literal; redirect drops target; reads one cookie | Extend as-is | Add `next=` and read all `cs_auth` cookies (characterization tests first, Task 1.1.7c); keep the literal and assert equality with `auth.AuthCookieName` from package `server` (no `middleware -> auth` edge) |
| `web-app/src/lib/contexts/AuthContext.tsx` | Gains tri-state, clock, channel, logout | Extend as-is | New logic lives in separate files (`useSessionClock.ts`, `authChannel.ts`, `expiryWarning.ts`) so the disposition is checkable |
| `web-app/src/lib/config.ts` interceptor | Hard `window.location.href = '/login'` without `next` | Extend as-is | Targeted change in Story 1.2.3 via the new facade export |
| `Header.tsx`, `login/page.tsx` | Grow by new behavior | Isolate via seam | New behavior lives in new components (`AuthIndicator`, `SignInSteps`) that the files import; the files gain a few lines |

---

## Migration Plan

- **Files**: `~/.stapler-squad/.../auth-sessions.json` gains optional `method` per session; `passkeys.json` gains optional `rp_id` per credential (Phase 2); in the token-only topology Phase 2 additionally creates `passkeys.json` when the flag is on. Both JSON `omitempty`. No SQL or ent schema change.
- **Reversibility**: forward-compatible both ways. Old binaries decode with Go's `encoding/json`, which ignores unknown fields (asserted by a test, Task 1.1.2a). After a downgrade the next save drops the fields; sessions keep working, and credentials lose only the origin label.
- **Zero-downtime strategy**: not applicable beyond additive fields; legacy rows without `method` load as `unknown` and are valid until expiry.
- **Rollback procedure**: revert the PR. For Phase 2 alone, set `passkey_proxy_enabled` off (default); credentials registered on the proxy origin stay in the store and are inert.

## Observability Plan

- **Logs** (info, structured, never code/cookie/token values): `auth_code_mint` (listener), `auth_code_exchange` (result, listener), `auth_logout` (listener, method), `auth_session_expired` (method). Warn: `passkey_origin_rejected` (reason, no secrets). `?code=` does not reach `middleware.Logging` (it logs only the status code); it reaches telemetry through `otelhttp.NewHandler` span attributes (the `otelhttp.NewHandler` calls in `Start` and `StartRemote`, `server/server.go:1777` and `:2197` on `origin/main`) and the proxy's own access log. Task 1.1.5d redacts the span attributes; the proxy log may retain a burned code, which is dead after use or 60s.
- **Metrics** (OTel via the injected `authMetrics`, bounded labels; `result` is an enum, never an error string): `auth_login_total{method,result}` (`ok`/`fail`), `auth_logout_total{listener}` with `listener` in {`local`,`remote`,`unknown`}, `auth_session_expired_total{method}`. The listener label comes from the injected `ListenerResolver`; unstamped requests (httptest) report `unknown`.
- **Alerts**: no new alerts required.

## Risk Control

- **Feature flag**: Phase 1 not gated (additive fields, new route, UI that degrades to legacy behavior when fields are absent). Phase 2 behind `passkey_proxy_enabled`, default off, until verified on the real proxy origin.
- **Rollback procedure**: revert the PR; or turn off `require_local_auth` and clear `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS` to restore the previous behavior; Phase 2 alone: flag off.
- **Staged rollout**: Phase 1 ships as two stacks of three PRs (PR A as A1 to A3, PR B as B1 to B3), so round-1 review reads a diff a person can hold at an auth boundary (sequencing, not a scope cut). A1 = Stories 1.1.0 to 1.1.3 (refactor-first, session method, status contract with the header path hint; 10 tasks). A2 = Story 1.1.4 plus Tasks 1.1.5a and 1.1.5b (logout, cookie policy, exchange redirect, `safeNextPath`; 5 tasks). A3 = Task 1.1.7c (characterization tests, the first commit), then Tasks 1.1.5c, 1.1.5d, 1.1.7a, 1.1.7b, Story 1.1.6 and Story 1.4.1 (the only stack PR that changes `middleware.Auth`, with its tests; 8 tasks). Each is independently green and reviewable. PR B (25 tasks) is likewise a stack based on A3: B1 = Epic 1.2, client auth state (Stories 1.2.1 to 1.2.3; 10 tasks); B2 = Epic 1.3, login page, chip, More row, banner, overlay, cross-tab hint (Stories 1.3.1 to 1.3.5; 10 tasks); B3 = Stories 1.4.2 and 1.4.3, e2e specs and docs (5 tasks). **Merge gate for the B stack**: the owner runs the real-proxy checklist (Task 1.4.3c) on a build of the B3 head (it contains A1 to A3 and B1 to B3) and records the result in the B3 description; B1, B2 and B3 merge in order only after that, while review stays per PR. The header-path hint (Task 1.1.3d, A1) may merge in A1 ahead of that run: it is additive, and a wrong hint can only mis-build the command that B2 ships, so the live-instance acceptance in Story 1.3.1 is a B-stack gate, not an A1 gate. Phase 2: owner enables the flag on one workspace after the manual proxy checklist (Task 2.4.2a).
- **Duplication gates**: several jest-mocked test files land together; Task 1.4.3b runs `make ready-duplication-gate-web` and raises the `jscpd` threshold only through the documented process if a mock-registration block is irreducible.

## Unresolved Questions

- [x] Does `HostGuard` accept the proxy `Origin` on POSTs? — CLOSED, VERIFIED: `guardOrigins()` adds `https://<TrustedProxyHost>` (`server/trusted_proxy_hosts.go:76-82`), wired at `server/server.go:2126`. The real-proxy confirmation that the proxy preserves `Host` still needs the owner's signed-in browser (blocks Phase 2 only).
- [ ] May the command prefix shown on the login page be `work ssh WORKSPACE_NAME --` in the public repo (it names a CLI, not a host), or should it be a generic `ssh WORKSPACE_NAME`? Default in this plan: `work ssh WORKSPACE_NAME --`, user-editable and remembered. — blocks Task 1.3.1a only for the default string — owner: repo owner. Moved to the PRD's Open Questions as the single remaining question.
- [ ] Does `--test-mode` bypass `setupLocalAuth`? — INFERRED no (ADR-005); confirmed by Task 1.4.2a's first command; fallback specified in ADR-005.
- [ ] The token header path is config-dir-derived (`localtoken.Path(config.GetConfigDir())`, `local_auth.go:37-43`) and moves under `instances/<name>/` or `workspaces/<hash>/`. DECIDED source: a server-provided non-secret home-relative hint (ADR-001 decision 8). — **gates the B stack, not A1**: Task 1.1.3d may merge in A1 first (additive, and a wrong hint only affects the command string built in B2); it blocks Task 1.3.1a's acceptance and the merge of B1 to B3, and closes only when the Story 1.3.1 live-instance acceptance criterion passes in default, instance and workspace modes — owner: implementer, result recorded in the B3 description.
- [ ] Does the owner want the `rate_limited` login variant? DECIDED: dropped (no limiter exists on the exchange; UX-14 amended). Reopen only if a limiter is added.

## Dependency Visualization

```
0.1.1 fast-forward onto origin/main (#1826 merged; HEAD has 0 commits beyond it, 498 behind)
 |
 | (owner step, no code, any time before Phase 2 build: 2.1.1b navigator.credentials.create probe on the real proxy origin)
 |
PR A1 (stack base)
1.1.0 prerequisites: 1.1.0a clock | 1.1.0b IsTrustedProxyHost + IsAllowedOrigin + depguard | 1.1.0c ListenerResolver type
 |
1.1.1 refactor-first (handlers.go helpers, characterization tests)
 |
 +--> 1.1.2 SessionMethod + SessionInfo (one commit, needs 1.1.0a)
 |        --> 1.1.3 status decorator + login_methods + 1.1.3d header path hint
 |
PR A2 (stacked on A1)
 |        --> 1.1.4 logout + CookiePolicy/Secure (needs 1.1.0b, 1.1.0c, 1.1.3)
 |                 --> 1.1.5a/b exchange redirect + safeNextPath
 |
PR A3 (stacked on A2; the only PR that edits middleware.Auth)
 |                 --> 1.1.7c middleware characterization tests (first commit of A3)
 |                 --> 1.1.5d span redaction (independent of the middleware)
 |                 --> 1.1.5c middleware next= --> 1.1.7a cookie tossing --> 1.1.7b (both edit middleware/auth.go: serial, after 1.1.7c)
 |                 --> 1.1.6 authMetrics (after 1.1.4, 1.1.5, 1.1.7 so it counts final call sites)
 |                 --> 1.4.1 Go chain test
 |
 +--> PR B1 (stack base, based on A3): 1.2.1a TS types/status fetch, 1.2.1b client safeNextPath, 1.2.1c socket-close registry (parallel with 1.1.x: disjoint files)
 |         --> 1.2.2 AuthContext/SessionClock/shared mock + nine suites (1.2.2b needs 1.2.1c) --> 1.2.3 assignLocation facade, interceptor, events   [end of B1]
 |                          |
 |        PR B2 (stacked on B1)
 |        +-----------------+---------------------+---------------------+
 |        v (1.2.1b, 1.2.3a) v (needs 1.2.2)       v (needs 1.2.2)       v (needs 1.3.2a)
 |   1.3.1 login page   1.3.2 header chip    1.3.4 banner/overlay   1.3.3 BottomNav row
 |        |                  |  (1.3.4 also needs 1.2.3, 1.3.1)          |
 |        +------------------+-----------+--------------------------------+
 |                                       v
 |                                 1.3.5 BroadcastChannel   [end of B2]
 |
 +--> 1.4.2a one-command spike (parallel)
                         PR A1 --> A2 --> A3: review round 1+2 (3.1.1) --> merge A1, A2, A3 in order
                         PR B1 (1.2.x) --> B2 (1.3.x) --> B3 (1.4.2b e2e two specs, 1.4.3a-c docs), stacked on A3
                                             --> owner real-proxy checklist (1.4.3c, on the B3 head; gates the whole B stack) --> review per PR --> merge B1, B2, B3 in order
Phase 2 (flag off by default; needs A1-A3 merged)
 2.1.1a origin unit spike --[owner: real proxy Host check, builds on the 2.1.1b probe]--> 2.2.1 RegisterOrigin + rp_id
   --> 2.2.2 per-request gate + mint-or-reuse/TTL (gate option is appended to 1.1.4c's remoteRouteOptions)
   --> { 2.2.3 topology wiring (T1 stack with withStatus=false, T2 reuse, composition test) | 2.2.4 BeginLogin filter }  (parallel: disjoint files)
   --> 2.3.1 Account UI --> 2.3.2 login passkey button --> 2.3.3 credential list
   --> 2.4.1 tests, 2.4.2 docs+owner checklist --> Review round 1+2 (3.1.2) --> merge Phase 2
```

---

## Phase 0: Base branch

### Epic 0.1: Land on PR #1826

**Goal**: This branch contains the trusted-proxy host code every later story assumes.

#### Story 0.1.1: Fast-forward onto `origin/main`
**As a** maintainer, **I want** this work based on `origin/main` after PR #1826, **so that** the trusted-host API and `HostGuard` Origin behavior are real code, not assumptions.
**Acceptance Criteria**:
- The branch contains `server/trusted_proxy_hosts.go` and builds.
  - *Given* branch `stapler-squadfederation` with no commits beyond `origin/main` (`git log --oneline origin/main..HEAD | wc -l` prints 0) and 498 behind, *When* `git merge --ff-only origin/main` runs, *Then* `git grep -n TrustedProxyHostsEnv -- '*.go'` lists `server/trusted_proxy_hosts.go` and `go build ./...` succeeds.
- The two Appendix facts are closed (done during this repair; re-check after the fast-forward).
  - *Given* the updated tree, *When* `git grep -n "func (s \*Server) IsTrustedProxyHost" -- server/` runs, *Then* it finds nothing yet (the accessor is Task 1.1.0b) and the Appendix still says VERIFIED for Origin acceptance.
**Files**: none authored (planning artifacts only).

##### Task 0.1.1a: Fast-forward and build (XS)
- `git fetch origin main && git merge --ff-only origin/main` (untracked `project_plans/proxied-ui-auth/` is unaffected; there are no conflicts because HEAD has no unique commits). Run `go build ./...` and the `make gazelle` check; confirm clean.
- Files: none authored.

---

## Phase 1: Token mode (default on; PR A as a stack of three, then PR B as a stack of three)

### Epic 1.1: Server session contract (PR A)

**Goal**: `/auth/status` tells the truth for both listeners; token mode can sign out; cookies behave behind a TLS proxy; cookie tossing and `?code=` leakage are closed.

**Execution order and PR stack**: Story 1.1.6 is listed after Story 1.1.7 because it runs last (it counts the final call sites); stories are not renumbered. A1 = Stories 1.1.0 to 1.1.3; A2 = Story 1.1.4 plus Tasks 1.1.5a and 1.1.5b; A3 = Task 1.1.7c first, then Tasks 1.1.5c, 1.1.5d, 1.1.7a, 1.1.7b, Story 1.1.6 and Story 1.4.1.

#### Story 1.1.0: Prerequisites (no behavior change)
**As a** maintainer, **I want** an injectable clock, a trusted-host accessor and a listener seam before any behavior changes, **so that** later acceptance criteria are deterministic and layering is enforced.
**Acceptance Criteria**:
- `SessionManager` reads time only through an injected clock.
  - *Given* `NewSessionManager("", WithClock(fixed))`, *When* a session is created and validated across `fixed`, `fixed+12h`, *Then* expiry follows the fake clock; and `git grep -n "time.Now" -- server/auth/session.go` lists only the default-clock assignment.
- The trusted-host accessor exists and is lazy.
  - *Given* a `Server` whose list is set with `SetTrustedProxyHosts([]string{"app.example.test"})` after the accessor closure was taken, *When* `IsTrustedProxyHost("APP.example.test:8543")` is called, *Then* it is true (lowercased, port stripped) and `IsTrustedProxyHost("other.example.test")` is false.
- The allowed-origin accessor mirrors `HostGuard`'s allow-list.
  - *Given* the same trusted host, *When* `IsAllowedOrigin("https://app.example.test")` is called, *Then* it is true and `IsAllowedOrigin("https://evil.example.test")` is false; and it returns exactly what `guardOrigins()` admits (a test iterates `guardOrigins()` and asserts each is allowed).
- Layering is enforced by lint and by the scoping gate.
  - *Given* a file in `server/auth` importing `github.com/tstapler/stapler-squad/server`, *When* `make lint` runs, *Then* depguard reports it; *Given* a file in `server/auth` importing `.../server/middleware`, *Then* depguard does not report it (the new `pkg` entry is exact-match, so it denies only the parent; the existing `no_server_in_core` rule lists both `.../server` and `.../server/**` because bare globs did not match subpackages in a probe, `.golangci.yml:75-85`).
  - *Given* `tools/bzl/scoping/boundaries.txt` lines `server/auth !server/services` and `server/middleware !server/auth`, *When* the scoping boundaries check runs, *Then* it passes now and fails if either package gains the forbidden edge; `go list -deps ./server/middleware | grep -c 'server/auth'` prints 0 and `go list -deps ./server/auth | grep -c 'services/access'` prints 0.
- The listener seam type exists with a safe default.
  - *Given* an `httptest` request with no stamp, *When* the default `ListenerResolver` runs, *Then* it returns `unknown`.
**Files**: `server/auth/session.go`, `server/auth/session_test.go`, `server/trusted_proxy_hosts.go`, `server/trusted_proxy_hosts_test.go`, `.golangci.yml`, `tools/bzl/scoping/boundaries.txt`, `server/auth/listener.go` (new)

##### Task 1.1.0a: Injectable clock in `SessionManager` (S)
- Add `now func() time.Time` with `WithClock(func() time.Time)` option on `NewSessionManager`; replace all seven `time.Now()` sites in `session.go` (`origin/main` lines 101, 118, 148, 161, 181, 203, 247: load, save, ceremony create/validate, create TTL, validate, `removeExpired`). No behavior change; `go test ./server/auth/...` green.
- Files: `server/auth/session.go`, `session_test.go`

##### Task 1.1.0b: Exported `IsTrustedProxyHost`, `IsAllowedOrigin` and depguard rule (M)
- Add `func (s *Server) IsTrustedProxyHost(host string) bool` to `server/trusted_proxy_hosts.go` (normalise like `hostnameOf` in `server/middleware/hostguard.go`) and `func (s *Server) IsAllowedOrigin(origin string) bool`, a lazy wrapper over `guardOrigins()` so the logout Origin check and `HostGuard` share one allow-list (ADR-002 decision 4); add the depguard rule denying `github.com/tstapler/stapler-squad/server` (exact match only; do not add a `/**` entry, which would also deny `server/middleware` and `server/services/access`) from `**/server/auth/**` modelled on `no_server_in_core` (`.golangci.yml:75`); add two lines to `tools/bzl/scoping/boundaries.txt`, `server/auth !server/services` and `server/middleware !server/auth` (do not write `server/auth !server`: the check prefix-matches `d == forbidden || HasPrefix(d, forbidden+"/")` over `go list -deps`, which includes the package itself, so `!server` would always fail on `server/auth`; the parent import is covered by depguard alone); add a test in package `server` asserting the middleware `"cs_auth"` literal equals `auth.AuthCookieName`; `make gazelle`.
- Sized M (was S): it touches six files (`server/trusted_proxy_hosts.go` and its test, `.golangci.yml`, `tools/bzl/scoping/boundaries.txt`, the package-`server` test for the `cs_auth` literal, and the BUILD files `make gazelle` rewrites). Order inside the task: accessors and tests first, then the lint and scoping lines, so the two halves are separate commits.
- Files: `server/trusted_proxy_hosts.go`, `server/trusted_proxy_hosts_test.go`, `.golangci.yml`, `tools/bzl/scoping/boundaries.txt`, a package-`server` literal-equality test, generated BUILD files

##### Task 1.1.0c: `ListenerResolver` seam (XS)
- `type ListenerResolver func(*http.Request) string` plus default returning `unknown`, in `server/auth/listener.go`; two options hand it over because Go cannot overload one name across two option types: `WithListener(ListenerResolver)` is the `RouteOption` for `httpHandlers`, `WithLoginListener(ListenerResolver)` the `LocalLoginOption` for `LocalLogin` (same pair for the header hint: `WithHeaderHint`, `WithLoginHeaderHint`). In Tasks 1.1.4c, 2.2.2a and 2.2.3a read `WithListener` as `WithLoginListener` wherever it is passed to `NewLocalLogin`. `local_auth.go` supplies the real closure in Task 1.1.4c (it imports `access`; `server/auth` does not).
- Files: `server/auth/listener.go`

#### Story 1.1.1: Behavior-preserving extraction in `handlers.go` (Refactor-first)
**As a** maintainer, **I want** logout, cookie building and status assembly in single helpers, **so that** both listeners share one implementation before behavior changes.
**Acceptance Criteria**:
- Characterization tests pin current passkey `status` and `logout` output and pass before and after extraction. Assertions parse `Set-Cookie` attributes (Go emits `Path` before `Max-Age`; do not compare the raw string).
  - *Given* an `httpHandlers` with `requireLocalAuth` false, `r.TLS` set, and a `SessionManager` holding one `AuthSession` (token `t1`), *When* `POST /auth/logout` carries cookie `cs_auth=t1`, *Then* the response is 200, the parsed cookie has `Name=cs_auth`, `MaxAge<0`, `Path=/`, `HttpOnly`, `Secure`, `SameSite=Strict`, and `ValidateAuthSession("t1")` is false.
- `httpHandlers.logout` and `httpHandlers.status` call the new helpers with no change to the four existing keys.
  - *Given* `h.wa == nil` and `requireLocalAuth` true, *When* `GET /auth/status` has no cookie, *Then* the body is `{"auth_enabled":true,"has_credentials":false,"authenticated":false,"setup_active":false}` exactly as before.
- The loopback shortcut is pinned so extraction cannot drop it.
  - *Given* `IsLocalhostRequest(r)` true and `requireLocalAuth` false, *When* `GET /auth/status` is made, *Then* the body has `"auth_enabled":false,"authenticated":true` and no other keys beyond the existing ones.
**Files**: `server/auth/handlers.go`, `server/auth/handlers_characterization_test.go` (new), `server/auth/BUILD.bazel` (via `make gazelle`)

##### Task 1.1.1a: Characterization tests (S)
- Table-driven `httptest` tests with `t.Parallel()`; `SessionManager` built with an empty path (no disk I/O) and the Task 1.1.0a clock.
- Files: `server/auth/handlers_characterization_test.go`

##### Task 1.1.1b: Extract helpers (S)
- Extract `revokeAndClearCookie(w, r, sm, policy)`, `newSessionCookie(token, attrs)` and a status-assembly skeleton; `httpHandlers.logout`/`status` call them; `setAuthCookie` uses the builder. Run `go test ./server/auth/...` (all green) and `make gazelle`.
- Files: `server/auth/handlers.go`

#### Story 1.1.2: Stored method on sessions and the `SessionInfo` accessor (one commit)
**As a** status consumer, **I want** each session to record how it was created and when it ends, **so that** the UI can show method and time remaining.
**Acceptance Criteria**:
- The signature change and every caller land in one commit; the tree is never red.
  - *Given* the change, *When* `go build ./... && go vet ./server/auth/...` runs at that commit, *Then* both exit 0; and `git grep -n "CreateAuthSession" -- '*.go'` shows all 11 references inside `server/auth` updated.
- `CreateAuthSessionTTL(ttl, method)` persists `Method`; `SessionInfo(token)` returns method, created and expiry under the manager lock.
  - *Given* a `SessionManager` with clock fixed at `2026-11-25T10:00:00Z`, *When* `CreateAuthSessionTTL(12*time.Hour, local_code)` returns token `t1`, *Then* `SessionInfo("t1")` returns `{Method: local_code, CreatedAt: 2026-11-25T10:00:00Z, ExpiresAt: 2026-11-25T22:00:00Z}, true`.
- Legacy rows load as the legacy zero value and expired or revoked tokens return `false`.
  - *Given* an `auth-sessions.json` row `{"token":"t0","created_at":...,"expires_at":...}` with no `method`, *When* the manager loads it, *Then* `SessionInfo("t0").Method` is the legacy value (reported `unknown`); a row with `"method":"bogus"` also loads as legacy; and *Given* `t1` was revoked, *Then* `SessionInfo("t1")` is `_, false`.
- Stored and derived values are separate types.
  - *Given* the package, *When* a test enumerates `SessionMethod` constants (`local_code`, `passkey`) and `AuthMethod` constants (those plus `token`, `unknown`), *Then* the sets match ADR-001 and `CreateAuthSessionTTL` accepts only `SessionMethod`, a type-level guarantee stated in the function's doc comment (passing an `AuthMethod` needs an explicit conversion); there is no failing-compile test because a test cannot assert non-compilation.
- Old binaries ignore the new field.
  - *Given* a sessions file written with `method`, *When* decoded into the pre-change struct shape in a test, *Then* decoding succeeds and the token is still present.
**Files**: `server/auth/session.go`, `server/auth/localtoken.go`, `server/auth/webauthn.go` (callers: exchange passes `local_code`; `FinishRegistration`/`FinishLogin` pass `passkey`), `server/auth/session_test.go`

##### Task 1.1.2a: `SessionMethod`, `AuthMethod`, field, accessor and all callers (L)
- Add both newtypes; `Method` (`json:"method,omitempty"`) parsed at load (unknown maps to legacy); change `CreateAuthSessionTTL`/`CreateAuthSession` signatures; add `SessionInfo`; update all callers and write legacy/forward-compat/enumeration tests, in one commit (one worker, no wave pause).
- Files: `server/auth/session.go`, `localtoken.go`, `webauthn.go`, `session_test.go`

#### Story 1.1.3: Shared status decorator with `login_methods`
**As a** login page, **I want** the listener's real login methods and my session's method and expiry, **so that** I render only what works.
**Acceptance Criteria**:
- Cookie-authenticated callers get `method`, `expires_at`, `expires_in_seconds`; anonymous callers get only the four keys plus `login_methods`.
  - *Given* a `LocalLogin` and session `t1` (`local_code`, expires in 41m30s on the fixed clock), *When* `GET /auth/status` carries cookie `cs_auth=t1`, *Then* the body has `"authenticated":true,"method":"local_code","expires_in_seconds":2490`, an RFC 3339 `expires_at`, `"login_methods":["local_code"]`; and with no cookie the body has `"authenticated":false`, `"login_methods":["local_code"]` and no `method`/`expires_*` keys.
- Keys that stay per-handler are pinned.
  - *Given* `LocalLogin.status`, *Then* `has_credentials` is always false there; *Given* `httpHandlers.status`, *Then* `has_credentials` and `setup_active` come from the store and setup manager exactly as in Story 1.1.1's output.
- Token-mode and remote-access-plus-token handlers agree on session cookies.
  - *Given* `httpHandlers` with `h.wa == nil`, `requireLocalAuth` true and a `local_code` session `t1`, *When* `GET /auth/status` carries cookie `t1`, *Then* `authenticated`, `method`, `expires_in_seconds` and `login_methods` equal what `LocalLogin.status` returns for `t1` (`has_credentials` is allowed to differ by handler).
- No-auth loopback shortcut.
  - *Given* `IsLocalhostRequest(r)` and `requireLocalAuth` false, *When* `GET /auth/status` is made, *Then* there is no `method` and no `expires_*`, and `login_methods` is `[]`.
- Passkey plus token combination.
  - *Given* `h.wa != nil`, `requireLocalAuth` true and one stored credential, *When* an anonymous `GET /auth/status` is made, *Then* `login_methods` is `["local_code","passkey"]`, `has_credentials` is true, and the four existing keys match Story 1.1.1; *and* a cookie holding the raw local token on this handler reports `authenticated:false` with no `method` (ADR-001 decision 6, pinned limitation).
- Passkey-only mode keeps its contract.
  - *Given* `h.wa != nil`, `requireLocalAuth` false and one stored credential, *When* an anonymous `GET /auth/status` is made, *Then* `login_methods` is `["passkey"]` and the four existing keys match Story 1.1.1's pinned output.
- The header path hint is non-secret, home-relative, and follows the config dir (pre-mortem #1).
  - *Given* a `LocalLogin` built with header path `<home>/.stapler-squad/auth/local-api-token.header`, `<home>/.stapler-squad/instances/dev/auth/local-api-token.header` and `<home>/.stapler-squad/workspaces/ab12cd/auth/local-api-token.header` (the path `localtoken.Path(configDir)` returns for the default, instance and workspace config dirs, with the dir injected so tests stay parallel), *When* an anonymous `GET /auth/status` is made, *Then* `local_token_header_hint` is the path minus `<home>/` in each case (for example `.stapler-squad/workspaces/ab12cd/auth/local-api-token.header`); a path outside `<home>`, containing `..`, or containing a character outside `[A-Za-z0-9._/-]` omits the key; `login_methods` lacking `local_code` omits it; and it is the only extra key an anonymous caller sees besides `login_methods`.
- The hint is emitted only when token login is on, and never in passkey-only mode (information minimization).
  - *Given* `requireLocalAuth` true (or `LocalLogin` mounted) and a valid header path, *When* an anonymous `GET /auth/status` is made, *Then* `local_token_header_hint` is present; *Given* passkey-only mode (`h.wa != nil`, `requireLocalAuth` false, no `LocalLogin`, a header path nevertheless supplied by `local_auth.go`), *When* an anonymous `GET /auth/status` is made, *Then* the key is absent and the body's key set equals Story 1.1.1's pinned set plus `login_methods`; and `local_auth.go` passes no hint option when `setupLocalAuth` is not active.
- Raw-token cookie and Bearer behavior on `LocalLogin`; uncacheable responses.
  - *Given* a cookie whose value is the raw local token, *When* `GET /auth/status` is made on `LocalLogin`, *Then* `method` is `token`, `expires_at` and `expires_in_seconds` are absent; *Given* a Bearer-presented session token and no cookie, *Then* `authenticated` follows validation but `method` and `expires_*` are absent; and every status response has `Cache-Control: no-store` and `Vary: Cookie`.
**Files**: `server/auth/status.go` (new), `server/auth/localtoken.go`, `server/auth/handlers.go`, `local_auth.go`, `server/auth/status_test.go` (new)

##### Task 1.1.3a: `SessionStatus` struct, `Authenticator` interface, decorator (M)
- Typed struct (embedded base plus `omitempty` pointers); `Authenticator` implemented by `LocalValidator` (raw token maps to `token`) and `SessionManager`; both `status` handlers call the decorator for the extra keys only; headers added. Expiry is `ceil(ExpiresAt - now)` seconds, never negative. Cookie-only per ADR-001 decision 4.
- Files: `server/auth/status.go`, `localtoken.go`, `handlers.go`

##### Task 1.1.3b: Compute `login_methods` from what is mounted (S)
- `LocalLogin` mounted or `requireLocalAuth` adds `local_code`; `h.wa != nil` adds `passkey`; passed via constructor/`RouteOption`, not request data. The mux is shared, so the value is not per-listener (ADR-001 decision 5). In the token-only topology with the Phase 2 flag on, `LocalLogin` does not register `/auth/status` at all (Task 2.2.3a), so `httpHandlers` computes `login_methods` there and must list both `local_code` (from `requireLocalAuth`) and `passkey` (from `h.wa`).
- Files: `server/auth/status.go`, `handlers.go`, `localtoken.go`

##### Task 1.1.3c: Tests incl. both-handler agreement and bounded output (S)
- `t.Parallel()`; assert exact key sets for anonymous callers (no leakage; the hint is the one allowed extra key); one case per AC above.
- Files: `server/auth/status_test.go`

##### Task 1.1.3d: Header path hint in `/auth/status` (S)
- `local_auth.go` computes the hint once from `localtoken.Path(config.GetConfigDir())` (the path the token file is actually written to, so `STAPLER_SQUAD_INSTANCE` and workspace modes are right by construction), strips the `$HOME/` prefix, applies the allowlist from the AC, and passes it as an option (`WithHeaderHint(string)`) to `LocalLogin` and `httpHandlers`; the status decorator emits `local_token_header_hint` (`omitempty`). The hint holds only a home-relative config path: no hostnames, no token.
- Files: `local_auth.go`, `server/auth/status.go`, `localtoken.go`, `handlers.go`, `status_test.go`

#### Story 1.1.4: Local logout, cookie policy, `Secure` behind a TLS proxy
**As a** user in token mode, **I want** to sign out in one click, **so that** my 12h cookie is dead server-side.
**Acceptance Criteria**:
- `POST /auth/logout` on the local routes revokes and clears; it is idempotent and POST-only.
  - *Given* `RegisterLocalLoginRoutes(mux, l, true)` and session `t1`, *When* `POST /auth/logout` carries `cs_auth=t1`, *Then* 200, a clearing parsed cookie with `Path=/` and `MaxAge<0`, and `SessionInfo("t1")` is `_, false`; *When* `GET /auth/logout` is sent, *Then* 405; *When* `POST /auth/logout` has no cookie, *Then* 200.
- The local Bearer token is never revoked and a raw-token cookie is only cleared.
  - *Given* a cookie whose value is the raw local token, *When* `POST /auth/logout` is made, *Then* the cookie is cleared and a following `POST /auth/local-login/code` with `Authorization: Bearer <token>` still returns 200; and a Bearer-presented session token with no cookie is not revoked by logout.
- No double registration when passkey routes own `/auth/logout`.
  - *Given* `withStatus=false` (remote access on), *When* `RegisterLocalLoginRoutes` and `RegisterRoutes` are both applied to one mux, *Then* the mux does not panic and `POST /auth/logout` is served by `httpHandlers`.
- Origin is checked against the server's allowed-origin set, not `r.Host` (defense in depth; the same set `HostGuard` uses, so one allow-list decides and a proxy that rewrites `Host` does not turn every Sign out into a 403).
  - *Given* trusted host `app.example.test` and an `IsAllowedOrigin` predicate over it, *When* `POST /auth/logout` carries `Origin: https://app.example.test` with `Host: app.example.test`, *Then* 200; with the same Origin and `Host: localhost:8543` (a rewritten Host), *Then* 200; with `Origin: https://evil.example.test` on either Host, *Then* 403 and the session survives; with no `Origin`, *Then* 200.
- Cookie policy per kind (ADR-002 table).
  - *Given* trusted host `app.example.test`, *When* the exchange request has `Host: app.example.test`, `X-Forwarded-Proto: https`, `r.TLS == nil`, *Then* the `LocalCode` cookie is `Secure` and `SameSite=Lax`; with `Host: localhost:8543` and the same header, *Then* it is not `Secure`; with `r.TLS != nil`, *Then* it is `Secure`.
  - *Given* a request stamped `remote` (resolver returns `remote`), *When* `httpHandlers.logout` clears, *Then* the output equals Story 1.1.1's pinned output (`Secure`, `Strict`) unchanged.
  - *Given* a request not stamped remote (plain-HTTP loopback in the remote-on topology), *When* `httpHandlers.logout` clears, *Then* `Secure` follows the request-derived rule (false on plain loopback) so the clear is accepted, and the server-side revoke still happens.
- The shared `RegisterRoutes` call site receives the new options.
  - *Given* a test in package `main` that builds the remote-on mux through `remoteRouteOptions(srv, requireLocalAuth)` and `serverauth.RegisterRoutes`, *When* an unstamped request and a request stamped `remote` each `POST /auth/logout`, *Then* the `remote`-stamped clear equals Story 1.1.1's pinned output, the unstamped one follows the request-derived rule, and (with the Phase 2 gate option appended later) an unstamped `:8444`-shaped begin-registration request carrying a valid setup token still reaches setup-token registration; the test fails if `remoteRouteOptions` returns no `WithListener` option, so a missed call-site change is caught.
  - *Given* a test that serves requests through the real `Start` and `StartRemote` handler chains (as `server/server_hostguard_test.go:134` does) rather than a hand-injected stamp, *When* `POST /auth/logout` is served by `:8444` and by `:8543`, *Then* the `:8444` clear equals Story 1.1.1's pinned output and the `:8543` clear follows the request-derived rule.
**Files**: `server/auth/localtoken.go`, `server/auth/cookie.go` (new), `server/auth/handlers.go`, `server/auth/localtoken_test.go`, `server/auth/cookie_test.go` (new), `local_auth.go`, `local_auth_test.go` (new), `main.go` (the one call-site line, required)

##### Task 1.1.4a: Logout route and same-origin check (M)
- Register `POST /auth/logout` under `withStatus`; handler calls `revokeAndClearCookie`; Origin, when present, must satisfy the injected `IsAllowedOrigin` predicate (Task 1.1.0b), not `r.Host`; a rejected Origin is a 403 before any revoke.
- Files: `server/auth/localtoken.go`, `localtoken_test.go`

##### Task 1.1.4b: `CookiePolicy`, builder, `Secure` rule; `httpHandlers.logout` adoption (M)
- `cookie.go`: `sessionCookieAttrs(r, policy, isTrustedProxyHost func(string) bool, listener ListenerResolver)`; table tests for TLS, trusted-proxy-forwarded-HTTPS, untrusted host, plain loopback, stamped remote. Used by exchange (set), `LocalLogin` logout and `httpHandlers.logout` (clear, per ADR-002 decision 2).
- Files: `server/auth/cookie.go`, `cookie_test.go`, `handlers.go`

##### Task 1.1.4c: Wiring seam and the shared `RegisterRoutes` call site (M)
- `local_auth.go` builds the `ListenerResolver` closure (over `access.RequestRecordFrom`) and passes it with `srv.IsTrustedProxyHost` into `NewLocalLogin` (via `WithListener`) in `setupLocalAuth`. It also exposes `remoteRouteOptions(srv *server.Server, requireLocalAuth bool) []serverauth.RouteOption` returning `RequireLocalAuth(...)` plus `WithListener`, the trusted-host predicate, metrics (Task 1.1.6a adds them) and cookie policy, and later the Phase 2 gate (Task 2.2.2a). `main.go` is a required edit of exactly one line: `serverauth.RegisterRoutes(srv.Mux(), ..., serverauth.RequireLocalAuth(requireLocalAuth))` at line 1497 becomes `serverauth.RegisterRoutes(srv.Mux(), ..., remoteRouteOptions(srv, requireLocalAuth)...)` (VERIFIED on origin/main: `initRemoteAuth(ctx, srv, ..., remotePort, requireLocalAuth bool)` receives `srv` and `requireLocalAuth` but no `cfg`, so the helper takes exactly those two; anything else it needs, such as the feature flag, it reads inside `local_auth.go` through state `setupLocalAuth` already stored, never through a new `initRemoteAuth` parameter, which would be a second `main.go` edit). Add the AC's tests, including the real `Start`/`StartRemote` chain case. Run `make gazelle`; `go list -deps ./server/auth | grep -c services/access` must print 0.
- Files: `local_auth.go`, `local_auth_test.go`, `main.go` (line 1497 only), `server/auth/BUILD.bazel`

#### Story 1.1.5: Friendly code failure, hardened `next=`, `?code=` redaction
**As a** user with an expired link, **I want** to land on the sign-in page with an explanation and my target preserved, **so that** I know to run the command again.
**Acceptance Criteria**:
- A bad, used or expired code redirects to the login page with one generic error.
  - *Given* `SignInCode` `c1` minted at `10:00:00` and the clock at `10:01:01`, *When* `GET /auth/local-login?code=c1&next=/sessions/abc` is made, *Then* 302 to `/login?error=invalid_code&next=%2Fsessions%2Fabc`; and an unknown code yields the identical response (no oracle).
- `safeNextPath` rejects loops and injection (ADR-006 decision 4).
  - *Given* each of `/auth/local-login?code=c9`, `/login`, `/login/x`, `/login?x=1`, `%2Flogin`, `/auth/status`, `/auth`, `//evil.example.test`, `/\evil.example.test`, `/a\b`, `/a%5Cb`, `/%2f%2fevil.example.test`, a value with `\r\n`, a value with a tab, a value with U+0000, a 3,000-character path, `https://evil.example.test`, `javascript:alert(1)`, *When* a valid exchange completes with that `next`, *Then* the redirect is `/`; and `/sessions/abc?tab=diff` is preserved.
- Middleware navigations keep the target.
  - *Given* token mode and no cookie, *When* `GET /sessions/abc?tab=diff` is made, *Then* 302 to `/login?next=%2Fsessions%2Fabc%3Ftab%3Ddiff`; and `GET /api/x` still returns 401 JSON.
- Exchange headers and session hygiene.
  - *Given* a request that already carries live session cookie `old`, *When* a valid exchange completes, *Then* the response has `Referrer-Policy: no-referrer`, a new `cs_auth` is set and `SessionInfo("old")` is `_, false`.
- `?code=` does not reach span attributes.
  - *Given* the server's real `otelhttp` wrapper with an in-memory span recorder, *When* `GET /auth/local-login?code=c1` is served, *Then* no recorded span attribute value (any key) contains `c1`, and the query-bearing keys the vendored otelhttp emits (enumerated in the task's first step) read `code=REDACTED` or are absent.
**Files**: `server/auth/localtoken.go`, `server/auth/safenext.go` (new, moves `safeNextPath`), `server/middleware/auth.go`, `server/middleware/auth_test.go`, `server/server.go` or a new `server/telemetry_redact.go` (span redaction), tests

##### Task 1.1.5a: Exchange failure redirect, headers, revoke presented session (S)
- Replace the plaintext 401 with the redirect; add `Referrer-Policy`; revoke any presented `cs_auth` sessions on successful exchange.
- Files: `server/auth/localtoken.go`, test

##### Task 1.1.5b: Harden `safeNextPath` (S)
- Implement ADR-006 decision 4 in `safenext.go`; table tests for every value in the AC; the client mirror in Task 1.2.1b copies the same vectors.
- Files: `server/auth/safenext.go`, `safenext_test.go`

##### Task 1.1.5c: Middleware `next=` (S)
- Lands in PR A3, after Task 1.1.7c's characterization tests are committed. Add `next` (path+query) to the 302 using a local copy of the validation with the same vector table (no `middleware -> auth` import; the `"cs_auth"` literal stays, with the equality test from Task 1.1.0b).
- Files: `server/middleware/auth.go`, `auth_test.go`

##### Task 1.1.5d: Redact `?code=` in otelhttp span attributes (M)
- First step: print the attribute keys the vendored `otelhttp` records for the target (`go doc` or a recorded span) and check whether `access.WithRequestRecord` stores the URL. Then overwrite those keys with a redacted query for `/auth/local-login` (set from an inner handler or via a span-processor/exporter wrapper, whichever the first step shows is complete) and test with the SDK's in-memory span recorder through the real wrapper (the `otelhttp.NewHandler` calls at `server/server.go:1777` and `:2197` on `origin/main`). Document in the how-to that the proxy log may retain a burned code until it is used or 60s.
- Files: `server/server.go` or `server/telemetry_redact.go`, `server/telemetry_redact_test.go`

#### Story 1.1.7: Cookie tossing
**As a** user on a shared proxy domain, **I want** a stale or planted `cs_auth` cookie not to lock me out, **so that** sign-in and sign-out always recover.
**Acceptance Criteria**:
- Any valid `cs_auth` wins.
  - *Given* a request carrying two `cs_auth` cookies, the first unknown and the second a live session `t1`, *When* `GET /auth/status` is made, *Then* `authenticated:true` and the method is `t1`'s; *When* `GET /api/ping` goes through `middleware.Auth`, *Then* 200.
- Logout revokes every presented value.
  - *Given* cookies `cs_auth=t1` and `cs_auth=t2` (both live), *When* `POST /auth/logout` is made, *Then* both `SessionInfo` calls return `_, false` and a host-only clearing cookie is emitted.
- No loop with one bad cookie.
  - *Given* two unknown `cs_auth` cookies, *When* a navigation `GET /sessions/abc` arrives, *Then* 302 to `/login?next=...` once, and after a valid exchange the next request is authenticated.
- Every first-cookie reader is converted (found with `git grep -n 'r.Cookie(' -- 'server/*.go'`: `middleware/auth.go:181`, `localtoken.go:74`, `handlers.go:366` in `getAuthToken`, which feeds `isAuthorised`, `isAuthorisedBySession`, the status handler and `logout`).
  - *Given* cookies `cs_auth=stale` then `cs_auth=t1` (live), *When* `getAuthToken`-based callers run, *Then* each of the following accepts the request: `getAuthToken` returns a token that validates (it returns the first presented value that validates, else the first value, so a header Bearer is still the fallback); `isAuthorised` is true on a begin-registration request; `isAuthorisedBySession` is true on `GET /auth/credentials`; and `POST /auth/credentials/{id}/revoke` is authorised.
  - *Given* the finished change, *When* `git grep -n 'r\.Cookie(' -- 'server/*.go' ':!*_test.go'` runs, *Then* no line is in `server/auth` (the middleware may keep its own copy); a test in `server/auth` greps its own package sources for `r.Cookie(` and fails if one appears.
- Characterization first, then table tests on the credential read path (this is the authentication path for the whole listener, pre-mortem #6).
  - *Given* the pre-change commit, *When* Task 1.1.7c lands first, *Then* `middleware.Auth` characterization tests (valid cookie, absent cookie, Bearer, raw-token cookie, `/auth/` exemption, navigation versus API 401) pass before and after the change.
  - *Given* `cs_auth` values that are empty, whitespace-only, under the wrong-case name `CS_AUTH`, duplicate-live or unknown, each presented alone and in both orders next to a live `t1`, *When* `middleware.Auth` and the status handlers run, *Then* an empty or whitespace value never authenticates, the cookie-name match is exact, and the outcome does not depend on order (a live value anywhere wins; none live gives 401).
  - *Given* `cs_auth=t1` presented three times plus `t2`, *When* `POST /auth/logout` runs, *Then* `RevokeAuthSession` is called once per distinct token (two calls, counted with a spy), so the global lock and disk write happen once per token, not once per cookie.
  - Round 1 review assigns a security reviewer lens to Tasks 1.1.5c and 1.1.7a specifically (Story 3.1.1).
**Files**: `server/middleware/auth.go`, `server/auth/localtoken.go`, `server/auth/handlers.go`, `server/auth/status.go`, tests

##### Task 1.1.7a: Read all `cs_auth` cookies (M)
- Shared helper `presentedSessionTokens(r)` using `r.Cookies()`; `authenticatedKind`, both status handlers, `revokeAndClearCookie`, `getAuthToken`, `isAuthorised` and `isAuthorisedBySession` use it (`getAuthToken` returns the first presented value that validates when a `SessionManager` is at hand, else the first; its Bearer fallback is unchanged); the middleware keeps its own copy of the cookie-name literal. Enumerate readers first with `git grep -n 'r.Cookie(' -- 'server/*.go'` and record the three-line result in the commit message. `revokeAndClearCookie` iterates a deduplicated set of presented values. Runs after Task 1.1.7c.
- Files: `server/middleware/auth.go`, `server/auth/handlers.go`, `localtoken.go`, `status.go`

##### Task 1.1.7b: Two-cookie tests (S)
- One case per reader in the AC above (stale-then-live order and live-then-stale order).
- Files: `server/middleware/auth_test.go`, `server/auth/status_test.go`, `localtoken_test.go`

##### Task 1.1.7c: Middleware characterization tests, first commit of PR A3 (S)
- Table tests pinning today's `middleware.Auth` behavior on the pre-change commit (per the AC), plus the empty, whitespace, wrong-case and duplicate table; they must pass unmodified after Tasks 1.1.5c and 1.1.7a. Runs before both.
- Files: `server/middleware/auth_characterization_test.go` (new)

#### Story 1.1.6: Counters and logs
**As an** operator, **I want** login, logout and expiry counted with bounded labels, **so that** I can see sign-in health without secrets in telemetry.
**Acceptance Criteria**:
- `auth_login_total{method,result}` increments on exchange and passkey finish.
  - *Given* an `authMetrics` built from a manual-reader meter and injected into `LocalLogin`, *When* one valid and one invalid code are exchanged, *Then* `auth_login_total{method="local_code",result="ok"}` is 1 and `{result="fail"}` is 1.
- `auth_logout_total` and `auth_session_expired_total` increment at the revoke and expiry-removal points.
  - *Given* a `SessionManager` built with `WithClock` and `WithMetrics`, session `t1` with `ExpiresAt` 12h after creation and the clock advanced 12h01m, *When* `ValidateAuthSession("t1")` runs twice, *Then* it returns false both times and `auth_session_expired_total{method="local_code"}` is 1 (counted once, at removal).
- Labels are bounded.
  - *Given* any recorded point, *When* label values are collected, *Then* `result` is in {`ok`,`fail`}, `method` in {`local_code`,`passkey`,`token`,`unknown`}, `listener` in {`local`,`remote`,`unknown`}, and no label contains a code, token or free text; an unstamped httptest request records `listener="unknown"`.
- Real listeners are classified.
  - *Given* requests served through the real `Start` and `StartRemote` chains (not a hand-injected stamp), *When* `POST /auth/logout` hits each, *Then* the recorded `listener` is `local` and `remote` respectively, and `listener="unknown"` is never recorded for a request served by either real listener.
- No globals.
  - *Given* the change, *When* `make lint` runs, *Then* `gochecknoglobals` reports nothing in `server/auth`.
**Files**: `server/auth/metrics.go` (new), `server/auth/session.go`, `server/auth/localtoken.go`, `server/auth/handlers.go`, `local_auth.go`, `server/auth/metrics_test.go` (new)

##### Task 1.1.6a: `authMetrics` struct, injection and info logs (M)
- `newAuthMetrics(meter metric.Meter) *authMetrics`; functional option `WithMetrics` on `NewSessionManager` and options on `LocalLogin`/`httpHandlers`; default `telemetry.GetMeter()` at the composition seam in `local_auth.go`; emit at the revoke and expiry points; log lines per the Observability Plan, including one debug line per exchange with the derived `Secure` decision and its inputs (TLS, forwarded proto, trusted host; no secrets); `make gazelle`. Runs after 1.1.4, 1.1.5, 1.1.7 so it counts the final call sites.
- Files: `server/auth/metrics.go`, call sites, `local_auth.go`

##### Task 1.1.6b: Tests incl. bounded labels (S)
- Files: `server/auth/metrics_test.go`

### Epic 1.2: Client auth state (PR B1)

**Goal**: The UI knows method, expiry and load state, never treats an error as "auth off", and redirects once with `next=`.

#### Story 1.2.1: Status types, strict fetch, client `safeNextPath`, socket-close registry
**As a** UI, **I want** typed optional status fields, a strict fetch, a shared path validator and one place that can close the client's own sockets, **so that** old servers and proxy HTML do not crash or mislead, the login page does not depend on the interceptor, and logout has a seam to close streams before it is built.
**Acceptance Criteria**:
- Optional fields parse; absent `login_methods` means legacy.
  - *Given* a response `{"auth_enabled":true,"has_credentials":false,"authenticated":false,"setup_active":false}`, *When* `getAuthStatus()` resolves, *Then* `loginMethods` is `undefined` and callers treat it as passkey.
- Non-JSON or non-OK responses are errors, not "no auth".
  - *Given* a `200` with `content-type: text/html` (proxy sign-in page), *When* `getAuthStatus()` runs, *Then* it rejects with a typed `AuthStatusError` whose discriminated `kind` is `html`; a thrown fetch (offline, DNS) gives `kind: "network"`; a non-2xx response gives `kind: "non-ok"`; and the request uses `cache: "no-store"`.
- The client `safeNextPath` mirrors the server's vectors.
  - *Given* the same vector table as Task 1.1.5b (`/login`, `/auth/local-login?code=c9`, `//evil.example.test`, `/\evil.example.test`, `%2F%2F`, control characters, 3,000 characters, `https://evil.example.test`), *When* `safeNextPath` runs, *Then* each yields `/` and `/sessions/abc?tab=diff#term` is preserved.
- A socket-close registry exists before any consumer (`wsUnaryPolicy.ts` exports only `markAuthRequired`, `isAuthRequired`, `createAuthRequiredInterceptor`, `createWsUnaryPolicyTransport` and flag helpers on `origin/main`; no close hook exists).
  - *Given* `registerSocketCloser(fn)` returns an unregister function and `closeAllClientSockets()` runs, *When* two closers are registered and one throws, *Then* both are called once, the throw is swallowed and logged, and an unregistered closer is not called; *and Given* the terminal socket pool (`web-app/src/lib/transport/terminal-socket-pool.ts`) and the watch transport (`watch-ws-transport.ts`) are constructed in their existing tests, *When* `closeAllClientSockets()` runs, *Then* each calls its own close path once.
**Files**: `web-app/src/lib/auth/passkey.ts`, `web-app/src/lib/auth/safeNextPath.ts` (new), `web-app/src/lib/auth/__tests__/passkey.test.ts`, `web-app/src/lib/auth/__tests__/safeNextPath.test.ts` (new), `web-app/src/lib/transport/socketRegistry.ts` (new), `web-app/src/lib/transport/terminal-socket-pool.ts`, `web-app/src/lib/transport/watch-ws-transport.ts`, `web-app/src/lib/transport/__tests__/socketRegistry.test.ts` (new)

##### Task 1.2.1a: Types, strict fetch, logout helper (S)
- Add `AuthMethod`/`LoginMethod` unions, optional fields, `AuthStatusError` with discriminated `kind` (`html` | `network` | `non-ok`), content-type check; keep `doLogout` and make it return `ok`.
- Files: `web-app/src/lib/auth/passkey.ts`, test

##### Task 1.2.1b: Client `safeNextPath` (S)
- Pure function implementing ADR-006 decision 4; vector table copied from Task 1.1.5b (kept in both test files with a comment pointing at the twin).
- Files: `web-app/src/lib/auth/safeNextPath.ts`, test

##### Task 1.2.1c: Socket-close registry and registrants (S)
- New `socketRegistry.ts` exporting `registerSocketCloser(fn) => unregister` and `closeAllClientSockets()`; the terminal socket pool and the watch transport register their existing close paths when constructed and unregister on dispose. No dependency on auth code, so it runs in wave 2 beside 1.2.1a/b and is finished before Task 1.2.2b uses it. Streams elsewhere (for example `CDPViewer.tsx`) are not covered; they close with their page navigation, stated in the how-to (Task 1.4.3a).
- Files: `web-app/src/lib/transport/socketRegistry.ts`, `terminal-socket-pool.ts`, `watch-ws-transport.ts`, test

#### Story 1.2.2: Tri-state context, `SessionClock`, shared mock, nine suites
**As a** component author, **I want** one context exposing load state and remaining time, **so that** nothing navigates on a fetch error.
**Acceptance Criteria**:
- Fetch failure sets `loadState:"error"` and leaves `authEnabled` unchanged.
  - *Given* a status fetch that rejects with `AuthStatusError`, *When* `AuthProvider` mounts, *Then* `loadState` is `"error"`, `errorKind` carries the error's `kind`, `authEnabled` is not forced to false, and `router.replace` is never called.
- Remaining time follows the monotonic anchor and recomputes on visibility.
  - *Given* fake timers and a status `expires_in_seconds: 600`, *When* `jest.advanceTimersByTime(60_000)` runs, *Then* `SessionClock` reports 540 seconds; after a simulated `visibilitychange` following a 5-minute suspend it re-fetches status before reporting `expired`.
- `ExpiryWarning` thresholds.
  - *Given* remaining 601s, *Then* `none`; 600s, *Then* `soon`; 120s, *Then* `imminent`; 0s after a confirming refetch, *Then* `expired`.
- A confirmed clock expiry runs the same handler as a 401 (WebSocket-only pages).
  - *Given* a registered session-expired handler and a terminal-only page with no ConnectRPC call, *When* `expires_in_seconds` reaches 0 and the confirming refetch returns `authenticated:false`, *Then* the handler is called once with `reason: "expired"`; and a refetch returning `authenticated:true` does not call it.
- Logout closes the client's sockets through the registry, then revokes, then navigates.
  - *Given* a closer registered through `registerSocketCloser` and `doLogout` mocked to resolve ok, *When* `logout()` runs, *Then* the closer was called once, `doLogout` was called once, and `@/lib/nav` navigation to `/login?reason=signed_out` happens once, after both; *When* `doLogout` rejects, *Then* the closer was still called, the error is returned as `ok:false`, and no navigation happens.
- The refresh floor is observable (REQ-12).
  - *Given* fake timers and an `AuthProvider` exposing `refreshIntervalMs` (30000), *When* `focus` and `visibilitychange` fire ten times across 20 seconds, *Then* `getAuthStatus` was called at most once after the initial load; and after `advanceTimersByTime(refreshIntervalMs)` one more focus event triggers exactly one further call.
- Existing suites keep working with the shared helper.
  - *Given* the nine suites that reference `@/lib/contexts/AuthContext` (`RootShell.test.tsx`, `main.test.tsx`, `SessionServiceContext.test.ts`, `OmnibarContext.test.tsx`, `Header.test.tsx`, `BottomNav.test.tsx`, `account/__tests__/page.test.tsx`, `ConfigPageContent.test.tsx`, `pathname-characterisation.test.tsx`), *When* each is migrated to `makeAuthContextValue(overrides)` (the two that mock only `AuthProvider` also gain a `useAuth` that returns it), *Then* the full `cd web-app && bunx jest --no-coverage` passes with no type errors (not a file list).
**Files**: `web-app/src/lib/contexts/AuthContext.tsx`, `web-app/src/lib/auth/useSessionClock.ts` (new), `web-app/src/lib/auth/expiryWarning.ts` (new), `web-app/src/lib/auth/__tests__/` (new tests), `web-app/src/test-utils/authContextMock.ts` (new), the nine test files above

##### Task 1.2.2a: `useSessionClock` and `expiryWarning` (S)
- Pure `expiryWarning(remainingSeconds)` and the hook with `performance.now()` anchor, 30s refresh floor, `visibilitychange`/`pageshow` recompute; Jest fake timers with pinned system time.
- Files: `web-app/src/lib/auth/useSessionClock.ts`, `expiryWarning.ts`, tests

##### Task 1.2.2b: `AuthContext` tri-state (L)
- Add optional `loadState`, `errorKind`, `method`, `expiresInSeconds`, `loginMethods`, `refreshIntervalMs` (exposed so the 30s floor is testable with fake timers); refresh on focus/visibility and at most every 30s; keep the last known state on refresh failure; `logout()` calls `closeAllClientSockets()` from Task 1.2.1c (needs it, wave 2), calls `doLogout`, then navigates via `@/lib/nav`. Heavy: tri-state, visibility and channel hook-up touch several modules.
- Files: `web-app/src/lib/contexts/AuthContext.tsx`, test

##### Task 1.2.2c: Shared mock helper and migrate all nine suites (M)
- `makeAuthContextValue(overrides)` with safe defaults; migrate the nine suites; `RootShell.test.tsx` and `main.test.tsx` also get a mock for the new shell children (done together with Task 1.3.4b's mount).
- Files: `web-app/src/test-utils/authContextMock.ts` and the nine test files

##### Task 1.2.2d: Clock-expiry consumer (S)
- When `ExpiryWarning` is `expired` and the confirming refetch says `authenticated:false`, call the registered session-expired handler (Task 1.2.3b's registry), at most once per load.
- Files: `web-app/src/lib/contexts/AuthContext.tsx` or `web-app/src/lib/auth/useExpiryWatcher.ts` (new), tests

#### Story 1.2.3: 401 interceptor keeps `next`, never loops
**As a** user whose session ended, **I want** to return to my page after signing in, **so that** I do not lose my place.
**Acceptance Criteria**:
- The facade has an imperative hard navigation, covered by its contract tests.
  - *Given* `assignLocation("/login?x=1")` imported from `@/lib/nav`, *When* called in the memory implementation, *Then* it records the path (`impl.memory`), the router implementation calls `window.location.assign` (stubbed in jsdom), and `exports.test.ts` and `nav-contract.tsx` list the new export.
- Redirect carries a validated `next`.
  - *Given* the page `/sessions/abc?tab=diff#term` and an `Unauthenticated` ConnectRPC error, *When* the interceptor fires, *Then* `assignLocation` is called with `/login?reason=expired&next=%2Fsessions%2Fabc%3Ftab%3Ddiff%23term`.
- Unsafe or looping targets are dropped.
  - *Given* current paths `/login`, `/auth/local-login?code=c9`, `//evil.example.test`, *When* the client `safeNextPath` runs, *Then* each yields `/`.
- 401 from `/auth/*` does not redirect; one redirect per load.
  - *Given* a 401 on `GET /auth/status`, *When* the interceptor sees it, *Then* no navigation happens; and *Given* two 401s in one load, *Then* exactly one navigation (a module-level guard that resets on reload; `sessionStorage` outlives the load and would silence a second expiry); and *Given* a first 401, a re-authentication (a status fetch returns `authenticated:true`, which clears the guard), then a second 401 in the same tab, *Then* the handler fires twice in total (the expire, re-login, expire-again test). The loop guard is scoped to the same page load and the same `next`.
- Interactive pages show the overlay instead of redirecting (wired in Story 1.3.4); the redirect remains for non-interactive pages.
  - *Given* a registered overlay handler, *When* a 401 arrives on `/sessions/abc`, *Then* the handler is called with `reason: "expired"` and `assignLocation` is not called.
**Files**: `web-app/src/lib/nav/history.ts`, `impl.types.ts`, `impl.router.tsx`, `impl.memory.tsx`, `index.ts`, `testing-mock.ts`, `web-app/src/lib/nav/__tests__/exports.test.ts`, `__tests__/nav-contract.tsx`, `web-app/src/lib/config.ts`, `web-app/src/lib/auth/authEvents.ts` (new), tests

##### Task 1.2.3a: `assignLocation` facade export (M)
- Add `assignLocation(path)` to the nav facade (hard navigation by design so latches reset) and update its eight files and tests; stub `window.location.assign` in jsdom.
- Files: the nav files listed above

##### Task 1.2.3b: Interceptor, auth event bus (M)
- Replace the hard `href` in `config.ts` with a `navigateToLogin(reason)` that calls `assignLocation`; add `onSessionExpired(handler)` registry in `authEvents.ts`; `safeNextPath` comes from Task 1.2.1b. The one-redirect guard is module state, cleared whenever a status returns `authenticated:true`, never `sessionStorage`.
- Files: `web-app/src/lib/config.ts`, `authEvents.ts`, tests

##### Task 1.2.3c: Re-auth reload (XS)
- After re-auth success, call `window.location.reload()` (clears `markAuthRequired` and `parked` latches, per ADR-003). The socket-close hook is not created here; it is Task 1.2.1c.
- Files: `web-app/src/lib/auth/authEvents.ts`, tests

### Epic 1.3: Login page and session UI (PR B2)

**Goal**: Visitors see how to sign in; signed-in users see method, time left and Sign out on desktop and phone.

#### Story 1.3.1: Mode-aware login page with copyable command
**As a** visitor in token mode, **I want** the page to tell me exactly what to run and re-check for me, **so that** there is no dead end.
**Acceptance Criteria**:
- Token mode shows steps and no passkey button.
  - *Given* status `{"login_methods":["local_code"],"authenticated":false,...}`, *When* `/login` renders, *Then* a heading "Sign in to Stapler Squad", the three numbered steps and a copy button are present and `getByRole("button",{name:/register passkey/i})` is absent.
- The command is built client-side from allowlisted pieces, with a visible placeholder and no secret and no `next` (ADR-006). The builder contract is `signInCommand(origin, label?, headerHint?) -> string | null`: an invalid or absent label yields the placeholder form, an invalid or absent hint yields the default-path form, only a bad origin yields `null`.
  - *Given* `window.location.origin` `https://app.example.test`, path `/sessions/abc`, and no saved `WorkspaceLabel`, *When* the page renders, *Then* the command text contains the bare word `WORKSPACE_NAME` (no `<`, `>` or quote around it) highlighted by a `data-testid="workspace-placeholder"` element, `local-api-token.header` and `https://app.example.test/auth/local-login?code=`, does not contain `next` or `/sessions/abc`, and contains no token value; after the user types `ws1` it shows `ws1` and `localStorage` holds `ws1`.
- Hostile inputs never reach the shell string.
  - *Given* workspace labels `a'b`, `$(id)`, a backtick, a newline, `a;b`, `a"b`, `a b`, `ws’x`, `ws＇x`, a 64-character label, and the leading-dash labels `-N`, `-F` and `--`, *When* typed into the input, *Then* the input refuses them with the inline hint and the command keeps the `WORKSPACE_NAME` placeholder (and `signInCommand(origin, label)` called directly with each returns the placeholder form, never the hostile text); and *Given* a stored `localStorage` value that fails `^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`, *Then* it is discarded on read.
  - *Given* origins `https://a'b.example.test`, `https://a$(id).example.test`, `https://a;b.example.test`, *When* the builder runs, *Then* it returns `null` and the page shows "Open this page from its normal address to get a sign-in command".
  - *Given* a label `ws1` and origin `https://app.example.test`, *When* the generated command is run through `sh -n` in a node-environment Jest test, *Then* it parses; and the round-trip test (`printf %s <shQuote(x)>` through `sh` returns `x`) passes for `'`, `$(id)`, backtick, newline, `;`, `"`, U+2019, U+FF07 and a 10,000-character string.
  - *Given* the nesting rule (ADR-006 decision 2), *When* the finished command is wrapped once more by `shQuote` and run through `sh -c 'printf %s <wrapped>'`, *Then* the output equals the finished command exactly, and the builder's own output applies `shQuote` to the remote command once (a test asserts the remote part is one single-quoted word).
  - *Given* the command with the placeholder unreplaced, *When* it is run in `sh`, `bash` and `zsh` (the shells available to the node test; skipped with a recorded reason if absent) with a file named `WORKSPACE_NAME` in the cwd, *Then* no file named `--` or any other file is created and the shell reports an ordinary command failure.
- The header path comes from the server hint, never from a hard-coded default when a hint exists (pre-mortem #1).
  - *Given* status `local_token_header_hint: ".stapler-squad/workspaces/ab12cd/auth/local-api-token.header"`, *When* the page renders, *Then* the command refers to that path as `"$HOME/<hint>"` inside the single-quoted remote command and does not contain `.stapler-squad/auth/`; *Given* hostile hints (`a'b`, `$(id)`, a backtick, a newline, a space, `../x`, `a/../b`, an absolute `/etc/x`, a 300-character path), *Then* the builder ignores them and uses the default `.stapler-squad/auth/local-api-token.header` with the page note "Using the default location. If the command fails, your config directory may differ."; *Given* the hint absent (old server), *Then* the same default and note; and the hint and every test fixture are hostname-free.
- Live-instance acceptance (gates the merge of the B stack, not A1; result recorded in the B3 description).
  - *Given* a real instance in default mode, one under `STAPLER_SQUAD_INSTANCE=<name>` and one in workspace mode, *When* the command the page generates for each (workspace name replaced; the remote part run on that machine in place of `work ssh`) is executed, *Then* each prints a working `/auth/local-login?code=` link which, opened in a browser, makes `GET /auth/status` return `authenticated:true`. The automated half is Story 1.1.3's hint-versus-token-path test.
- Phone sign-in has a real path: paste the printed link (UX-70; reconciles the zero-dead-ends metric on phones).
  - *Given* the token-mode page at `https://app.example.test/login` on a 375px viewport, *Then* the step-2 text says to open the link in this browser or paste it into the field "Paste the sign-in link", and the "On a phone?" line says to run step 1 on a computer and then paste the link here; *Given* the pasted text `https://app.example.test/auth/local-login?code=abc123_-XYZ` and the button "Open link" pressed, *Then* `assignLocation` is called once with exactly `/auth/local-login?code=abc123_-XYZ` (rebuilt from the parsed code, no `next`, no pasted host); *Given* pasted values with another origin (`https://evil.example.test/auth/local-login?code=a`), another path (`/api/x?code=a`), no code, a code with `&`, `#`, a space or a control character, a code longer than 256 characters, `javascript:alert(1)` and an empty string, *Then* `parseSignInLink` returns `null`, nothing navigates, and the inline hint "That doesn't look like a sign-in link from this page. Copy the whole link the command printed." appears (not red); and the pasted string is never written to a URL, log, `localStorage` or analytics event.
- First focus, expired variant and the unedited-placeholder hint (UX-09, UX-12, S1 edge case).
  - *Given* the page loads in token mode, *Then* `document.activeElement` is the h1 and the first `userEvent.tab()` lands on the "Workspace name" input or the Copy button, never the logo (UX-09); *Given* `?reason=expired`, *Then* the h1 reads "Your session ended. Sign in again." and `router.replace` is never called (UX-12); *Given* the workspace name is unedited, *Then* the line "Replace WORKSPACE_NAME with your workspace name before running" is visible under the input without `role=alert` or an error style, and disappears once a valid name is entered.
- Contrast and focus rings use passing tokens (verified numbers in `design/ux.md` S1/S2).
  - *Given* the new login styles, *Then* notice text for failures uses `vars.color.errorText` (not `vars.color.error`, 3.18:1 light and 4.13:1 dark on the red tint), the existing `error` style is left untouched so passkey mode stays byte-for-byte, and the `<pre>` and input borders use a token that is at least 3:1 against `cardBackground` in light and dark (`textMuted`, 5.06 and 5.04; not `borderColor` 1.25/1.38 or `borderStrong` 2.41 light); the token test lives in Task 1.3.4c.
- Copy gives feedback and has a no-clipboard fallback.
  - *Given* `navigator.clipboard` undefined, *When* the copy button is pressed, *Then* the command text is selected and the message "Press Ctrl/Cmd+C to copy" is shown; and with the clipboard available the label becomes "Copied" and a `role="status"` region announces "Command copied".
- The page re-checks on focus and via a button, and navigates once authenticated to the validated `next`.
  - *Given* status polls `authenticated:false` then `authenticated:true`, *When* the window `focus` event fires, *Then* `router.replace` is called once with `safeNextPath(next)`.
- State variants: expired, bad code, error, passkey mode unchanged.
  - *Given* `?reason=expired`, *Then* the headline reads "Your session ended. Sign in again."; *Given* `?error=invalid_code` (or an unsupported `?error=rate_limited`), *Then* the text states links last 60 seconds and work once; *Given* `loadState:"error"`, *Then* a "Can't reach the server" panel with Retry appears and `router.replace` is not called; *Given* `login_methods` absent and `has_credentials:true`, *Then* the existing passkey sign-in renders unchanged.
- Error kinds, loading text and the CA divider (UX-15, UX-16, UX-17, UX-22, S1).
  - *Given* `loadState:"error"` with `errorKind:"html"`, *Then* the page shows "Your workspace sign-in may have expired" with "Reload page" and "Retry" buttons and no sign-in steps; with `errorKind` `network` or `non-ok`, *Then* "Can't reach the server" with Retry; *When* Retry succeeds, *Then* the panel is replaced by the correct mode view, and *When* it fails, *Then* the alert text changes to "Still can't reach the server" so it re-announces.
  - *Given* fake timers and a pending status fetch, *When* 8000 ms pass, *Then* the status text changes from "Checking auth status..." to "Still checking. The server is slow to respond." and nothing navigates.
  - *Given* `https:` and `login_methods:["local_code"]`, *Then* the CA-certificate divider is absent; *Given* `https:` in passkey mode, *Then* it is still shown.
- Accessibility.
  - *Given* the rendered page, *When* axe runs, *Then* zero WCAG AA violations; the command is in a focusable `<pre tabIndex=0>`; the emoji logo is `aria-hidden`.
**Files**: `web-app/src/app/login/page.tsx`, `web-app/src/app/login/SignInSteps.tsx` (new), `web-app/src/app/login/login.css.ts`, `web-app/src/lib/auth/signInCommand.ts` (new), tests (incl. a `@jest-environment node` file for the shell round trip), `web-app/src/app/route-meta.ts` (verify row unchanged)

##### Task 1.3.1a: `signInCommand` builder, allowlists, `shQuote`, `WorkspaceLabel` storage (M)
- Pure function `signInCommand(origin, workspaceLabel?, headerHint?) -> string | null` per ADR-006: invalid or absent label gives the `WORKSPACE_NAME` placeholder form, bad origin gives `null`; label regex `^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`; `shQuote` applied once to the whole remote command (nesting rule); no trailing newline; unit tests plus the `sh -n`, round-trip, nesting and unreplaced-placeholder tests; the header path comes from the allowlisted `headerHint` argument (`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,200}$`, no `..` segment, no leading `/`; interpolated as `"$HOME/<hint>"` inside the one single-quoted remote command) and falls back to the default `.stapler-squad/auth/local-api-token.header` with a page note when the hint is absent or hostile; hostname-free. No `next` parameter exists on the builder. The same module exports `parseSignInLink(input, origin) -> string | null` (accepts only same origin, path `/auth/local-login`, one `code` parameter matching `^[A-Za-z0-9_-]{1,256}$`; returns the rebuilt relative URL), with its own table test (`PastedSignInLink`).
- Files: `web-app/src/lib/auth/signInCommand.ts`, tests

##### Task 1.3.1b: `SignInSteps` component and page integration (L)
- Steps, paste-link field and "Open link" button (calls `parseSignInLink`, then `assignLocation`), copy button with `aria-live` region, placeholder editing with live validation and the unedited-placeholder hint, new failure notice style on `errorText`, focus/visibility re-check, six variants plus the html/network error kinds, 8s still-checking text, CA divider hidden in token mode, axe, clipboard fallback; page keys off `loginMethods`; `:focus-visible` rules in `login.css.ts`; no dimming via opacity. Depends on Task 1.2.1b (`safeNextPath`), 1.2.2 and Task 1.2.3a (`assignLocation`).
- Files: `login/page.tsx`, `SignInSteps.tsx`, `login.css.ts`, tests

##### Task 1.3.1c: Route metadata check (XS)
- `/login` row in `route-meta.ts` must still match the page title; run `route-meta.test.ts`. No new page is added.
- Files: `web-app/src/app/route-meta.ts` (only if title changed)

#### Story 1.3.2: `AuthIndicator` chip in the Header
**As a** signed-in user, **I want** a chip showing how I am signed in and for how long, **so that** I am never surprised by expiry.
**Acceptance Criteria**:
- Chip shows method and coarse remaining time with an accessible name.
  - *Given* status `method:"local_code"`, `expires_in_seconds:2520`, *When* the Header renders, *Then* a button named "Signed in with sign-in link, expires in 42 minutes. Open account menu" with `aria-expanded="false"` and `aria-controls="auth-menu"` (no `aria-haspopup`, no `role=menu`) is present and its visible text includes "42m"; its name is recomputed with the visible text once per minute and is not in a live region, so it is read only when the chip takes focus.
- The popover (a disclosure, not an ARIA menu) has method, absolute expiry, Account, Sign out; keyboard works; one wording.
  - *Given* the chip is activated with Enter or Space, *Then* `getByRole("group",{name:"Session"})` (id `auth-menu`) shows "Method: Sign-in link", "Expires 18:42 (in 42 min)" (local time format), and a list with the "Account" link and the "Sign out" button in that DOM order; `aria-expanded` is `true`; Tab moves Account then Sign out in DOM order; Escape closes and returns focus to the chip; focus leaving the popover or a click outside closes it; no arrow-key handling is required. The method label table in `design/ux.md` is the single wording source ("Sign-in link"); the chip's accessible name uses "sign-in link" in lowercase mid-sentence only.
- Sign out revokes and returns to the login page.
  - *Given* `logout` resolves ok, *When* "Sign out" is chosen, *Then* `doLogout` was called once, `closeAllClientSockets` (the Task 1.2.1c registry, spied) was called before it, and `router.replace("/login?reason=signed_out")` is called; the login page shows "You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged."
- Hidden when auth is off; no countdown noise.
  - *Given* `authEnabled:false`, *Then* no chip renders; *Given* remaining 72 hours of session time, *Then* the chip text is "Signed in" with no countdown; *Given* a ticking minute, *Then* the chip's text node is not inside an `aria-live` region.
- Near-expiry state is not color-only.
  - *Given* remaining 540s at a width above 768px (the only widths where the chip renders), *Then* the chip text reads "9m" with an "Expires soon" label always shown beside it (no separate 600px rule), using the warning tokens and an icon.
- Sign out in flight, on failure and from a stale tab (UX-53, UX-54, UX-55).
  - *Given* Sign out is activated twice quickly, *Then* one `doLogout` call is made and the item reads "Signing out..." with `aria-disabled` at full text contrast; *Given* `logout` resolves `ok:false`, *Then* an inline `role=alert` "Couldn't sign out. Check your connection and try again." appears, the menu stays open and the item is re-enabled, and after a second consecutive failure the sentence "Closing this tab and clearing site data also removes the cookie." is added; *Given* the session was already revoked in another tab, *When* Sign out is chosen, *Then* the idempotent 200 leads to the same navigation and the same signed-out notice with no error.
- Refresh failure is visible as text, not only a dot (UX-32, UX-73).
  - *Given* a periodic status refresh that fails after `ready`, *Then* the chip keeps the last known text and never switches to signed-out; the chip shows a small dot plus visually hidden text appended to its accessible name ("connection check failed, showing last known time"), not a `title` alone; the popover gains the non-live line "Couldn't refresh. Showing the last known time."; and a later successful refresh removes all three.
- Breakpoints, focus and Account entry (design open point 3).
  - *Given* viewport 800px, *Then* the chip is visible and an Account entry exists (chip menu); *Given* 899px and 900px, *Then* at no width is there neither the chip menu Account nor the nav Account link; *Given* 768px, *Then* the chip is not rendered in the header; *Given* keyboard Tab onto the chip and a menu item, *Then* a `:focus-visible` outline defined in `AuthIndicator.css.ts` is present (computed style assertion), and the chip slot reserves layout space while `loadState` is not `ready`.
**Files**: `web-app/src/components/layout/AuthIndicator.tsx` (new), `AuthIndicator.css.ts` (new), `Header.tsx`, `Header.css.ts`, `AuthIndicator.test.tsx` (new), `Header.test.tsx`

##### Task 1.3.2a: Component and menu (M)
- Imports from `@/lib/nav`; tokens `warningBg/warningText`; reduced-motion respected; `:focus-visible` rules; `// +feature:` marker in the first 10 lines.
- Files: `AuthIndicator.tsx`, `AuthIndicator.css.ts`, `AuthIndicator.test.tsx`

##### Task 1.3.2b: Header integration, breakpoints, Account entry, layout reservation (M)
- Place the chip outside the existing `max-width: 1099px` and `768px` hide rules or give it its own; remove the nav Account link only at 900px and above; keep an Account link in the hamburger nav; width-reserved placeholder while loading; run `make registry-generate` and commit changed registry files.
- Files: `Header.tsx`, `Header.css.ts`, `Header.test.tsx`, `docs/registry/features/*.json`

#### Story 1.3.3: Phone entry in the BottomNav More sheet
**As a** phone user, **I want** the same indicator and Sign out in the More sheet, **so that** sign-in state exists below 768px.
**Acceptance Criteria**:
- The More sheet shows a row with method and remaining time and a Sign out button.
  - *Given* viewport 375px and status `method:"local_code"`, `expires_in_seconds:2520`, *When* the More sheet opens, *Then* a row "Signed in (link) - 42m" and a "Sign out" button with minimum 44px target are present, and Escape closes the sheet.
- Sign out behaves like the Header's.
  - *Given* the More sheet is open, *When* "Sign out" is pressed, *Then* the same `logout` flow runs and the sheet closes.
  - *Given* a failed periodic refresh, *Then* the row keeps the last known time and its second line reads "Couldn't refresh, last known time" (static text in the `Session` group, not live), and the Sign out button stays enabled (UX-73).
  - *Given* `logout` resolves `ok:false`, *Then* an inline `role=alert` "Couldn't sign out. Check your connection and try again." appears under the button, the sheet stays open and the button is re-enabled (UX-54).
**Files**: `web-app/src/components/layout/BottomNav.tsx`, `BottomNav.css.ts`, `BottomNav.test.tsx`

##### Task 1.3.3a: More-sheet row (S)
- Reuse the `AuthIndicator` menu content via the shared presentational piece produced by Task 1.3.2a, not a second copy. Depends on 1.3.2a.
- Files: `BottomNav.tsx`, `BottomNav.css.ts`, test

#### Story 1.3.4: Pre-expiry banner, session-expired overlay and collapse bar
**As a** user mid-task, **I want** a warning before expiry and a non-destructive re-sign-in screen after, **so that** I keep my drafts.
**Acceptance Criteria**:
- Warning banner at 10 and 2 minutes with the command and announcements at thresholds only.
  - *Given* fake timers and `expires_in_seconds: 700`, *When* 100s pass, *Then* a non-modal banner appears with a copy action and a `role="status"` message "Session ends in 10 minutes"; when 480s more pass, *Then* it updates to "2 minutes" once; the announcement region did not change between thresholds.
- Overlay on 401 keeps state.
  - *Given* the Omnibar contains draft text "fix login bug" and a 401 arrives, *When* the overlay opens, *Then* the draft is still in the DOM, focus moves into the dialog, and the dialog shows the sign-in command (same builder as the login page, no `next`), a "Check again" button and "Your session ended at 18:42".
- Overlay also opens on a confirmed clock expiry (WebSocket-only pages).
  - *Given* a terminal-only page and a confirmed expiry (Story 1.2.2), *Then* the same overlay opens once.
- Distinguish proxy failure from stapler-squad expiry.
  - *Given* a status fetch that returns proxy HTML, *Then* the overlay text says the workspace proxy sign-in expired, not "Your session ended".
- Re-auth reloads.
  - *Given* the overlay is open and status returns `authenticated:true`, *When* the check runs, *Then* `window.location.reload` is called once.
- "Keep looking at the page" collapse bar (design open point 2).
  - *Given* the overlay is open, *When* "Keep looking at the page" or Escape is chosen, *Then* the overlay collapses to `data-testid="session-expired-bar"` ("Session ended. Sign in again" button), the draft is still in the DOM, and the bar's button reopens the overlay with focus on the heading.
- Dismiss and overlay hints (UX-40, UX-48).
  - *Given* the 10-minute banner is dismissed, *Then* it stays hidden for that threshold only, the chip stays in warning style and the 2-minute banner still appears; if the Dismiss button had focus, focus moves to the chip.
  - *Given* the proxy-variant overlay, *Then* its text says reloading discards unsent input and to copy it first, "Go to sign-in page" is labeled as leaving the page, and no Stapler Squad command is shown.
- Suspend, extension and banner placement (UX-42, UX-43).
  - *Given* fake timers, a simulated 5-minute suspend and a `visibilitychange`, *Then* `getAuthStatus` is called before the banner shows or the overlay opens; a refetch with a later `expires_in_seconds` hides the banner and `expiry-announcer` says "Session extended until HH:MM" exactly once; *Given* `method:"token"` or more than 48h left, *Then* no banner renders; *Given* a focused control behind the banner area, *Then* the content container has `scroll-padding-top` at least the banner height (computed-style assertion in the a11y spec); *Given* `prefers-reduced-motion: reduce`, *Then* the banner has no slide transition.
- Overlay focus, three 401s and the sign-in page link (UX-46, UX-49, UX-50).
  - *Given* the overlay is open, *Then* Tab cycles heading, command, Copy, Check again, Go to sign-in page, Keep looking and wraps; Escape collapses to the bar; focus returns to the previously focused element when the overlay closes without a reload; *Given* three simultaneous 401s, *Then* exactly one overlay opens and `role=alertdialog` announces once; *Given* "Go to sign-in page" on `/sessions/abc`, *Then* `assignLocation` is called with `/login?reason=expired&next=%2Fsessions%2Fabc`.
- In-flight mutations keep their own error display; nothing is auto-retried (replaces the unverified "Not saved" pattern).
  - *Given* a mutation fails with the 401 that opened the overlay, *Then* the originating surface shows its own existing error state (no new shared component; `grep -rn "Not saved" web-app/src` finds nothing, and surfaces such as `ExportBundleModal` already render caught errors in a `role="alert"` banner), the request is not re-sent, and the page stays interactive (not `inert`) behind the overlay and the collapse bar.
- Cross-surface criteria tests (UX-67, UX-69) and the token-contrast guard, all in Task 1.3.4c.
  - *Given* `live-regions.test.tsx`, *Then* exactly the five live regions in `design/ux.md` exist with no ticking text inside any of them (Jest), and UX-67's "fewer than three announcements in a 12-minute pass" is a **Manual** screen-reader item in the owner checklist (Task 1.4.3c check 6), not an automated one; *Given* `dead-end.test.tsx`, *Then* for every state in S2, S7, S8 and S9 the test finds an enabled button or link whose activation changes state or navigates (UX-69, no dead end); *Given* `authContrastTokens.test.ts` (modelled on `web-app/src/styles/__tests__/overlayContrastTokens.test.ts`, which reads `theme.css.ts` literals), *Then* in `lightTheme` and `darkTheme` it asserts at least 4.5:1 for `errorText` over the red tint composited on `cardBackground`, `textMuted` over `cardBackground` and `warningText` over `warningBg`, and at least 3:1 for the chosen border token over `cardBackground`; a failing pair is fixed by choosing another existing token in the new component styles, never by editing a shared token without owner review.
- Mount does not break existing suites.
  - *Given* `ExpiryBanner` and `SessionExpiredOverlay` mounted once in the shell, *When* the full `cd web-app && bunx jest --no-coverage` runs, *Then* it passes including `RootShell.test.tsx` and `main.test.tsx` (which mock `AuthContext` with only `AuthProvider` and are updated to the shared helper).
**Files**: `web-app/src/components/auth/ExpiryBanner.tsx` (new), `SessionExpiredOverlay.tsx` (new), `SessionExpiredBar.tsx` (new), `.css.ts` files (new), `web-app/src/app/RootShell.tsx` (or the shell component that hosts global UI; mount point chosen in the task), `web-app/src/app/RootShell.test.tsx`, `web-app/src/main.test.tsx`, tests

##### Task 1.3.4a: `ExpiryBanner` (S)
- Driven by `useSessionClock`/`expiryWarning`; reduced motion; warning tokens plus text.
- Files: `ExpiryBanner.tsx`, css, test

##### Task 1.3.4b: `SessionExpiredOverlay`, shell mount, and shell-suite updates (L)
- `alertdialog`, focus trap and restore, subscribes via `onSessionExpired`, reuses the `SignInSteps` command piece; mounted once in the shell; updates `RootShell.test.tsx` and `main.test.tsx` (mock or render the new children with the shared auth mock); run `make registry-generate`.
- Files: `SessionExpiredOverlay.tsx`, css, shell mount file, `RootShell.test.tsx`, `main.test.tsx`, tests, `docs/registry/features/*.json`

##### Task 1.3.4c: Collapse bar and cross-surface criteria tests (M)
- `SessionExpiredBar` and the collapse/reopen behavior per `design/ux.md` S8; plus `live-regions.test.tsx` (UX-67 Jest half), `dead-end.test.tsx` (UX-69) and `authContrastTokens.test.ts`. Sized M (was S) for the three added test files. Records the dark-theme contrast result for the owner checklist; if the ADR-005 fallback is in force, adds the degraded criteria to Task 1.4.3c check 8.
- Files: `SessionExpiredBar.tsx`, `SessionExpiredOverlay.tsx`, css, tests, `web-app/src/components/auth/__tests__/live-regions.test.tsx`, `dead-end.test.tsx`, `web-app/src/styles/__tests__/authContrastTokens.test.ts`

#### Story 1.3.5: Cross-tab hint
**As a** user with several tabs, **I want** sign-out or sign-in in one tab to refresh the others, **so that** none shows stale state.
**Acceptance Criteria**:
- A sign-out broadcasts a refetch hint; the focus refresh remains the fallback.
  - *Given* two `AuthProvider`s sharing a mocked `BroadcastChannel("ssq-auth")`, *When* tab A signs out, *Then* tab B calls `getAuthStatus` once and shows the signed-out state.
- Missing `BroadcastChannel` is harmless.
  - *Given* `typeof BroadcastChannel === "undefined"` (jsdom), *When* the provider mounts and unmounts, *Then* no error is thrown and the channel is closed on unmount when present.
**Files**: `web-app/src/lib/auth/authChannel.ts` (new), `AuthContext.tsx`, tests

##### Task 1.3.5a: Guarded channel (S)
- Files: `authChannel.ts`, `AuthContext.tsx`, tests

### Epic 1.4: Verification, e2e and docs

**Goal**: The change is proven through the real middleware chain, one real browser spec, and documented.

#### Story 1.4.1: Go integration through the real chain (PR A3)
**As a** maintainer, **I want** a test through `HostGuard` plus `Auth` with a trusted host, **so that** a regression in ordering or Origin handling fails CI.
**Acceptance Criteria**:
- Full flow through the chain.
  - *Given* a test server with `require_local_auth`, trusted host `app.example.test` and a minted `SignInCode`, *When* the client does exchange, `GET /auth/status`, `GET /api/ping`, `POST /auth/logout`, `GET /api/ping` with `Host: app.example.test` and `Origin: https://app.example.test`, *Then* the statuses are 302, 200 (`authenticated:true`), 200, 200, 401.
- Bearer callers are unaffected.
  - *Given* the local token in `Authorization: Bearer`, *When* the same sequence runs without cookies, *Then* `GET /api/ping` is 200 before and after another session's logout.
- Cookie is `Secure` through the trusted proxy leg.
  - *Given* `X-Forwarded-Proto: https` on the trusted host, *When* the exchange completes, *Then* the `Set-Cookie` includes `Secure`.
- Cookie tossing recovers through the chain.
  - *Given* a stale `cs_auth` cookie sent before a live one, *When* `GET /auth/status` and `GET /api/ping` run, *Then* both succeed.
- The listener label is never `unknown` for a real listener (pre-mortem #4).
  - *Given* the server built with an injected manual-reader meter, *When* `POST /auth/logout` is served once through the chain the real `Start` builds (the `:8543` local listener) and once through the chain the real `StartRemote` builds (the `:8444` remote listener), *Then* `auth_logout_total` has exactly one data point with `listener="local"` and one with `listener="remote"`, and `git grep -n 'listener="unknown"\|"unknown"' -- server/server_auth_chain_test.go` shows the value only in the assertion that no data point carries it; an unstamped `httptest` request in `server/auth` unit tests still reports `unknown` (Story 1.1.6).
**Files**: `server/server_auth_chain_test.go` (new) (model on `server/server_hostguard_test.go:134`)

##### Task 1.4.1a: Chain test (M)
- `t.Parallel()`, injected clock, no `t.Setenv` for hosts (use `SetTrustedProxyHosts`); the metric assertion uses a manual-reader meter handed to the server through the `authMetrics` seam.
- Files: `server/server_auth_chain_test.go`

#### Story 1.4.2: Token-mode e2e spec (ADR-005, PR B3)
**As a** maintainer, **I want** one real-browser spec for token mode, **so that** the dead-end page cannot return unnoticed.
**Acceptance Criteria**:
- The one-command check answers whether `--test-mode` honors `require_local_auth`.
  - *Given* a test server whose `config.json` has `"require_local_auth": true`, *When* an anonymous `GET /api/ping` is sent, *Then* it returns 401; if it returns 200 the ADR-005 fallback is taken (Go chain test plus Jest; the PR records that the real served login page is then covered by Jest only) and the remaining criteria are replaced.
- The harness handles the two known blockers.
  - *Given* the opt-in server with `requireLocalAuth`, *When* it starts, *Then* seeding either uses `seedSessions: 0` or sends the local token as Bearer so it does not 401, and the spec reaches its server through that server object's URL (not `baseUrl()`), with the exception documented in `local-sign-in.ts` and the jest guard allowing exactly those files.
- A second spec covers viewport, axe, CLS and computed-style criteria (validation amendment).
  - *Given* the same opt-in server, *When* `auth-token-mode-a11y.spec.ts` runs, *Then* it covers UX-02 (320px, no horizontal scroll), UX-10 (375px phone line, 44px buttons), UX-24 (CLS below 0.01), UX-31 (chip at 768, 769, 899, 900), UX-33 (focus ring, 32px chip), UX-35 (44px, Escape, sheet closes), UX-51 (320px overlay scrolls internally), UX-56 (two actions at 1280 and 375), UX-64 (axe zero AA, both themes), UX-65 (focus-visible, target sizes), UX-66 (no opacity dimming, 4.5:1 text) and UX-68 (reduced motion); it carries `// @feature auth:token-mode`, no `waitForTimeout`, and ARIA/`data-testid` locators only.
- The ADR-005 fallback consequence is explicit.
  - *Given* Task 1.4.2a shows `--test-mode` ignores `require_local_auth`, *Then* every Playwright row degrades to Jest plus the Go chain test, UX-08, UX-55, UX-56 and the layout-only checks (UX-10, UX-24, UX-51) become Manual items with that reason, the PR records the list, and they become owner checklist check 8 (Task 1.4.3c).
- The spec covers the user journey and obeys conventions.
  - *Given* the opt-in server, *When* the spec opens `/login`, mints and exchanges a code, then signs out, *Then* the page shows the command and no passkey button, the header chip shows "Sign-in link", Sign out returns to `/login` and a reload stays signed out; the file starts with `// @feature auth:token-mode, ...`, has no `waitForTimeout`, and uses only `getByRole`/`data-testid` locators.
**Files**: `tests/e2e/helpers/test-server.ts`, `tests/e2e/helpers/local-sign-in.ts` (new), `tests/e2e/auth-token-mode.spec.ts` (new), `tests/e2e/auth-token-mode-a11y.spec.ts` (new), jest guard for `TEST_SERVER_URL`/`BASE_URL` if it needs the two-file exception

##### Task 1.4.2a: One-command check of `--test-mode` versus `require_local_auth` (XS)
- Start an isolated test server (ports from the e2e free-port helper) with the seeded config and run the anonymous `GET /api/ping`; record the result in ADR-005. Replaces the former wave-3 spike: reading `main.go` already answers it (INFERRED), so this is a 10-minute confirmation.
- Files: `project_plans/proxied-ui-auth/decisions/ADR-005-token-mode-e2e-coverage.md`

##### Task 1.4.2b: Server option, sign-in helper, spec (L)
- Add `requireLocalAuth` to the single-server path (config seeding, `seedSessions: 0` or Bearer seeding, token path exposure); helper reads `<testDir>/auth/local-api-token.header` and calls the mint endpoint; two specs per ADR-005 (`auth-token-mode.spec.ts` for the journey, `auth-token-mode-a11y.spec.ts` for viewport, axe, CLS and computed-style checks) sharing the helper, each with its own server in `beforeAll`. Verify with `cd tests/e2e && npx playwright test auth-token-mode.spec.ts auth-token-mode-a11y.spec.ts`.
- Files: `tests/e2e/helpers/test-server.ts`, `local-sign-in.ts`, `auth-token-mode.spec.ts`, `auth-token-mode-a11y.spec.ts`

#### Story 1.4.3: Documentation and generated files (PR B3)
**As a** reader, **I want** accurate docs, **so that** the security properties are not misrepresented.
**Acceptance Criteria**:
- A how-to explains token-mode sign-in, sign-out, expiry and what sign-out does not end.
  - *Given* `docs/how-to/sign-in-through-a-trusted-proxy.md`, *When* read, *Then* it describes the command, the 60s single-use link, the 12h session, sign-out scope (stapler-squad session only; open streams are closed client-side), that the proxy access log may retain a burned code, and contains no company hostname (`grep -ri` for the guard's patterns returns nothing).
- The dispatch doc stays accurate.
  - *Given* `docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md`, *When* updated, *Then* it links to the new how-to and still states the listener behind the proxy is unauthenticated unless `require_local_auth` is on and Bearer callers are unaffected.
- The how-to carries the owner checklist, a merge gate for the B stack (Task 1.4.3c).
  - *Given* `docs/how-to/sign-in-through-a-trusted-proxy.md`, *When* read, *Then* a section "Verify through the real proxy" lists eight checks, each with its expected observation: (1) `Host` preserved (the proxy host reaches the server unchanged; if the proxy rewrites it, Sign out must still work because the Origin check uses the allowed-origin set); (2) cookie `Secure` behind TLS (devtools `Set-Cookie` after the exchange shows `Secure` and `SameSite=Lax`, proving `X-Forwarded-Proto` arrives); (3) sign-in (command, link, header chip appears); (4) sign-out (the POST with the proxy `Origin` returns 200, the cookie is cleared, a reload stays signed out); (5) expiry (pre-expiry banner, then the overlay after expiry; a short-TTL build or a recorded partial check); (6) screen-reader pass (VoiceOver on the desktop browser and VoiceOver or TalkBack on the phone): the login page, the chip popover, and the two expiry announcements, counting messages for UX-67 (fewer than three in a 12-minute pass); (7) phone and 320px: sign in on the phone by running step 1 on a computer and pasting the printed link into the page, the More-sheet row and Sign out, layout at a 320px-wide window and 200% text zoom (UX-10, UX-51), and the dark-theme focus ring on the chip (UX-33); (8) only if Task 1.4.2a triggered the ADR-005 fallback: a walk-through of the degraded criteria UX-08, UX-10, UX-24, UX-51, UX-55 and UX-56 (marked N/A when the Playwright specs ran); and the owner's pass or fail per line is pasted into the B3 description before the B stack merges.
- The phone sign-in flow is documented.
  - *Given* `docs/how-to/sign-in-through-a-trusted-proxy.md`, *When* read, *Then* a section "Signing in from a phone" says a phone cannot run the command itself, step 1 runs on a computer with terminal access to the workspace, the printed link is copied to the phone (any channel) and pasted into the login page's "Paste the sign-in link" field, tapping the link in a messaging app may open an in-app browser with its own cookie jar (hence the paste field), and phone sign-in with no other device is not supported in Phase 1 (Phase 2 passkeys are the phone-native path).
- Docs requirement check (REQ-13).
  - *Given* the new and changed docs and tests, *When* the pre-push guard's hostname patterns are run over them (Task 1.4.3b), *Then* nothing matches, and Story 3.1.1's reviewer checklist repeats the check.
- Generated files and gates are clean.
  - *Given* the finished diff, *When* `make gazelle`, `make registry-generate` and `make ready-duplication-gate-web` run, *Then* `git status` shows no further changes and the duplication gate passes (or the threshold is raised through the documented process, with the irreducible `jest.mock` blocks named).
**Files**: `docs/how-to/sign-in-through-a-trusted-proxy.md` (new), `docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md`, `docs/reference/` status contract table (new section in an existing auth reference if present, else the how-to), `docs/registry/features/*.json`

##### Task 1.4.3a: Write and update docs (S)
- Include the `/auth/status` field table (anonymous vs cookie-authenticated, Bearer behavior), the logout route, flag `passkey_proxy_enabled` placeholder note for Phase 2, and which client streams sign-out closes (the terminal socket pool and the watch transport, Task 1.2.1c; others end with the page navigation).
- Files: the two docs

##### Task 1.4.3b: Generated-file hygiene (XS)
- `make gazelle`, `make registry-generate`, `gofmt -w`, `make lint`, `make ready-duplication-gate-web`; run the pre-push guard's hostname patterns over the diff's docs and tests (a docs-lint step for REQ-13, output attached to the PR); commit only touched files.
- Files: generated BUILD/registry files

##### Task 1.4.3c: Owner checklist in the how-to, merge gate for the B stack (XS)
- Write the "Verify through the real proxy" section (eight numbered checks, expected observation each, a place to paste results) into the how-to. The owner runs it on a build of the B3 head (PR A and PR B stacks) and records pass or fail in the B3 description; the B stack does not merge without it. Phase 2's `navigator.credentials.create` probe is separate (Task 2.1.1b).
- Files: `docs/how-to/sign-in-through-a-trusted-proxy.md`

---

## Phase 2: Passkeys on the proxy origin (flag `passkey_proxy_enabled`, default off; needs PR A merged)

### Epic 2.1: Feasibility

**Goal**: Know before building whether a proxy origin can verify.

#### Story 2.1.1: Origin and RP ID unit spike plus owner proxy check
**As a** maintainer, **I want** proof that go-webauthn verifies an `https://<host>` (no port) origin through a per-host instance, **so that** Phase 2 does not rest on inference.
**Acceptance Criteria**:
- A unit test registers a credential and logs in with a software authenticator against origin `https://app.example.test`.
  - *Given* a `Handler` seeded with `RegisterOrigin("app.example.test", "https://app.example.test")` and a request `Host: app.example.test`, *When* begin/finish registration then begin/finish login run with a go-webauthn test authenticator, *Then* both ceremonies verify; and with `RegisterOrigin` seeded as `https://app.example.test:8444` the finish fails with an origin mismatch (documents the existing failure). (This task needs a minimal `RegisterOrigin`; Task 2.2.1a hardens it.)
- The owner's real-proxy check is recorded.
  - *Given* the owner opens the UI through the real proxy with a build containing Task 2.2.1a, *When* the owner runs the checklist (Host preserved, `navigator.credentials.create` succeeds; `Origin` acceptance is already VERIFIED), *Then* the result (pass or the specific blocker from ADR-004) is written into ADR-004 and Phase 2 continues or stops.
- The early probe is recorded before the Phase 2 build.
  - *Given* the owner's real proxy origin, *When* the owner runs a `navigator.credentials.create` probe from devtools or a static page (no server change) and notes whether `Host` reaches the server unchanged, *Then* the result (success, or the `SecurityError`/blocker) is written into ADR-004 before Phase 2 planning is final; if it fails, Phase 2 stops before Story 2.2.1.
**Files**: `server/auth/webauthn_proxy_origin_test.go`, ADR-004

##### Task 2.1.1a: Unit spike with a test authenticator (S)
- Use whatever the existing `webauthn_test.go` uses for ceremonies; no network.
- Files: `server/auth/webauthn_proxy_origin_test.go`

##### Task 2.1.1b: Owner probe of `navigator.credentials.create` on the real proxy origin (XS)
- Owner step, no code and no server change, scheduled with wave 2 so the answer exists before Phase 1 spend completes (otherwise about 1.41M CU of Phase 2 rests on an unverified proxy assumption): open the real proxy origin, run a create-credential probe, note whether `Host` reaches the server unchanged, and write the result into ADR-004's "Probe result" line.
- Files: `project_plans/proxied-ui-auth/decisions/ADR-004-passkeys-on-the-proxy-origin.md`

### Epic 2.2: Server

**Goal**: Owner-controlled origins, a per-request session-only gate that does not regress `:8444`, the token-only passkey stack, per-origin credentials, shorter proxy session.

#### Story 2.2.1: `RegisterOrigin` and `rp_id` on credentials
**As an** owner, **I want** the proxy hosts I trust registered explicitly as WebAuthn origins, **so that** no request can add one.
**Acceptance Criteria**:
- Explicit registration produces a per-host instance with a port-less origin.
  - *Given* trusted hosts `["app.example.test"]`, *When* `RegisterOrigin("app.example.test","https://app.example.test")` is called, *Then* `webauthnForHost` for `Host: app.example.test:8543` returns an instance with `RPID:"app.example.test"` and `RPOrigins:["https://app.example.test"]`.
- Unknown hosts still fail closed and do not register dynamically on this path.
  - *Given* `Host: other.example.test` not in the list, *When* a ceremony begins, *Then* it fails with "no valid rpID" and no instance is added.
- Proxy RP IDs match exactly, not by suffix.
  - *Given* `RegisterOrigin("app.example.test","https://app.example.test")`, *When* a ceremony begins on the remote listener with `Host: x.app.example.test` (and with `Host: evilapp.example.test`), *Then* it fails with "no valid rpID", `proxyRPIDs` is unchanged, and the instance and 12h `PasskeyProxy` policy are not selected; *and* `Host: app.example.test` still selects the proxy instance, while a LAN RP ID (`onyx.local`) keeps its existing subdomain behavior.
- Credentials record their RP ID and legacy credentials load.
  - *Given* a credential registered on `app.example.test`, *When* the store is saved and reloaded, *Then* `RPID == "app.example.test"`; a credential with no `rp_id` loads with `RPID == ""` and remains usable on `:8444`.
**Files**: `server/auth/webauthn.go`, `server/auth/store.go`, tests

##### Task 2.2.1a: `RegisterOrigin` and `RPID` field (M)
- `RegisterOrigin` fills a `proxyRPIDs` set; `webauthnForHost` checks it first with `==` and never reaches `hostnameMatchesRPID` for a proxy RP ID (ADR-004 decision 2).
- Files: `server/auth/webauthn.go`, `store.go`, test

#### Story 2.2.2: Per-request session-only gate and mint-or-reuse session
**As an** owner, **I want** only an already-signed-in session to register a passkey from the proxied listener, **so that** a printed setup token cannot bootstrap one, while `:8444` keeps its setup-token bootstrap.
**Acceptance Criteria** (all three compositions; the gate is per request, keyed on the injected `ListenerResolver`, and fails closed when the stamp is absent):
- Remote access off, flag on (token-only topology).
  - *Given* the T1 stack (Story 2.2.3) and a valid setup token `s1`, *When* `POST /auth/register/begin?setup_token=s1` carries no cookie, *Then* 401 (and no setup token can exist because the `SetupManager` is inert); with cookie `cs_auth=t1` (`local_code`), *Then* 200 with creation options.
- Remote access on, flag on (shared mux).
  - *Given* routes mounted once by `initRemoteAuth` through `remoteRouteOptions(srv, requireLocalAuth)` (the composition test builds the mux through that helper, so a missing option fails the test, and serves requests through the real `Start`/`StartRemote` chains as `server/server_hostguard_test.go:134` does, not with a hand-injected stamp), a valid setup token `s1`, *When* the same `POST /auth/register/begin?setup_token=s1` is sent stamped `local` (`Host: app.example.test`), *Then* 401; *When* it is sent stamped `remote` (the `:8444` listener), *Then* 200 (the existing bootstrap is unchanged); and an unstamped httptest request is treated as local (401).
- The gate does not consume a setup token it refuses, and reads every `cs_auth` cookie.
  - *Given* remote on, flag on, a valid setup token `s1` and a valid session `t1`, *When* `POST /auth/register/finish?setup_token=s1&ceremony_key=k` is sent stamped `local` with `cs_auth=t1`, *Then* the request is treated as session-authorised, `setup_token` is ignored before any `Consume` call, and `h.setup.IsValid("s1")` is still true afterwards (a test counts `Consume` calls: zero); and *When* the same request is sent with no session, *Then* 401 and `s1` is still valid.
  - *Given* cookies `cs_auth=stale` then `cs_auth=t1` (live) on a `local`-stamped `POST /auth/register/begin`, *Then* 200 (the gate uses the shared `presentedSessionTokens`, Story 1.1.7).
- Flag off, either topology.
  - *Given* `passkey_proxy_enabled` false, *When* a request arrives, *Then* behavior equals `origin/main`: with remote on the setup-token flow works on both listeners as today; with remote off, a `POST /auth/register/begin` request returns not-found or forbidden and never reaches the `beginRegistration` handler (the assertion is "no registration handler ran", checked with a handler-entry counter, because `/auth/` bypasses `middleware.Auth` and the `/` catch-all may answer instead of a bare 404), and `/auth/status` `login_methods` has no `passkey`; and on any topology the proxy host is not a seeded RP ID so a proxy-host registration returns 4xx.
- Registration does not mint a replacement session and does not change the current one.
  - *Given* session `t1`, *When* `finishRegistration` succeeds, *Then* the response sets no new `cs_auth`, `SessionInfo("t1")` is unchanged, and the credential has `RPID == "app.example.test"`; and the `:8444` first-passkey flow (setup token, no session) still mints a session as before.
- Origin check uses the trusted host, not `primaryDomain`.
  - *Given* `Origin: https://app.example.test` and host `app.example.test` in the trusted list, *When* `begin` is called, *Then* it passes; with `Origin: https://evil.example.test`, *Then* 403.
**Files**: `server/auth/handlers.go`, `local_auth.go` (the gate option added to `remoteRouteOptions`), `local_auth_test.go`, `server/auth/webauthn.go` (`FinishRegistration` returns `(token string, minted bool)`; `FinishLogin` picks policy and TTL from the matched RP ID via a `proxyRPIDs` set), `server/auth/session.go`, `server/auth/handlers_test.go`, `server/auth/webauthn_test.go`

##### Task 2.2.2a: Per-request gate (M)
- Add an option `SessionOnlyOnProxy()` (it reads the resolver already supplied by `WithListener`, Task 1.1.0c) that makes `beginRegistration`/`finishRegistration` require `isAuthorisedBySession` (which reads all `cs_auth` cookies) unless the resolver says `remote`; fail closed on `unknown`. In `finishRegistration` the non-`remote` path skips the `setup_token` branch entirely so `h.setup.Consume` is never reached; add `SessionOnlyOnProxy()` to `remoteRouteOptions` when the flag is on (Task 1.1.4c's helper, so `main.go` needs no further change). Tests for the three compositions plus the two ACs above.
- Files: `server/auth/handlers.go`, `handlers_test.go`, `local_auth.go`, `local_auth_test.go`

##### Task 2.2.2b: Mint-or-reuse session and per-RP TTL/cookie policy (M)
- `webauthn.go`: `FinishRegistration` mints nothing when an authorised session is present; `FinishLogin` on a proxy RP ID mints a 12h `passkey` session and the handler sets the cookie with `PasskeyProxy` policy (`Lax`, ADR-002); other RP IDs keep 30 days and `PasskeyRemote`. Session `Method` is `passkey` in both cases.
- Files: `server/auth/webauthn.go`, `handlers.go`, `session.go`, tests

#### Story 2.2.3: Topology wiring and flag
**As an** owner, **I want** the feature off by default and, when on, working in both my topology (token only) and the remote-access one, **so that** the flag can be flipped on evidence.
**Acceptance Criteria**:
- In the token-only topology one handler owns `/auth/status` and `/auth/logout`, proven through behavior.
  - *Given* T1, flag on, `cfg.RequireLocalAuth` true and a mux built through the real wiring, *When* an anonymous `GET /auth/status` is made, *Then* the body has `"login_methods":["local_code","passkey"]` (so the passkey status contract is reachable); *When* the request carries `cs_auth=t1` (`local_code`), *Then* it also has `method` and `expires_in_seconds`; *When* `POST /auth/logout` carries `cs_auth=t1`, *Then* it is served by `httpHandlers` (a handler-entry counter on `httpHandlers.logout` is 1, none on `LocalLogin.logout`, which is not registered), the session is revoked and the cookie is cleared with the `PasskeyProxy`/request-derived policy.
  - *Given* the same wiring with the flag off, *Then* `setupLocalAuth` still registers `LocalLogin`'s status and logout (Phase 1 behavior unchanged) and `login_methods` is `["local_code"]`.
- Token-only topology constructs the stack once.
  - *Given* `remoteAccess == nil`, flag on, `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS=app.example.test`, *When* the server starts, *Then* one `CredentialStore`, one `Handler` (RP IDs and origins only the trusted hosts, `https://app.example.test`), an inert `SetupManager` (no `WatchFile`), a nil `InviteManager`, and exactly one `RegisterRoutes` on the mux exist; `passkeys.json` is created under the config dir.
- Remote-on topology reuses the existing handler.
  - *Given* `remoteAccess != nil`, flag on, *When* `startRemoteAccess` returns, *Then* `RegisterOrigin` is called once per trusted host on `remoteAccess.WAHandler` and no second `RegisterRoutes` runs.
- One `RegisterRoutes` per mux, asserted.
  - *Given* a composition test building both topologies on `http.NewServeMux()`, *When* wiring runs, *Then* neither panics and `POST /auth/register/begin` is registered exactly once.
- Flag off changes nothing.
  - *Given* `feature_flags.passkey_proxy_enabled` absent, *When* the server starts in either topology, *Then* no proxy RP IDs are registered, no `passkeys.json` is created by this feature, and no extra routes are mounted.
**Files**: `local_auth.go`, `main.go` (the two lines named in Tech Debt Disposition: the `remoteRouteOptions` call site from Task 1.1.4c and one post-`startRemoteAccess` call), `server/auth/BUILD.bazel`, `local_auth_test.go`

##### Task 2.2.3a: Token-only stack construction (L)
- In `local_auth.go` add `setupProxyPasskeys` (T1): `NewCredentialStore`, `NewHandler(trustedHosts, https origins, ...)`, inert `SetupManager`, nil `InviteManager`, `RegisterRoutes` once with `SessionOnlyOnProxy()`, `WithListener` and `RequireLocalAuth(true)`; build the stack only when `cfg.RequireLocalAuth` and the flag are both on; choose and document the `passkeys.json` location (the store's default config-dir path). **Route ownership**: `setupLocalAuth` ANDs its `withStatusRoute` argument with `!passkeyProxyEnabled(cfg)`, so in T1 with the flag on `RegisterLocalLoginRoutes(..., withStatus=false)` registers neither `GET /auth/status` nor `POST /auth/logout` and `httpHandlers` owns both (VERIFIED on `origin/main`: a method-specific `GET /auth/status` registered by `LocalLogin` would shadow the method-less `httpHandlers` pattern without a mux panic, hiding `passkey` from `login_methods`). The `main.go:516` call is unchanged because the flag is read inside `setupLocalAuth`. Heavy: about an epic of wiring that the first plan hid inside "mount routes".
- Files: `local_auth.go`, `server/auth/BUILD.bazel`

##### Task 2.2.3b: Remote-on reuse (S)
- After `startRemoteAccess` returns a non-nil `WAHandler`, call `RegisterOrigin` for each trusted host; `main.go` forwards one call.
- Files: `local_auth.go`, `main.go`

##### Task 2.2.3c: Flag read and composition test (M)
- Read the flag once in the seam; the composition test from the AC (both topologies, flag on and off), driven through the real `Start`/`StartRemote` chains; `make gazelle`.
- Files: `local_auth.go`, `local_auth_test.go`

#### Story 2.2.4: `BeginLogin` filters by RP ID
**As a** user, **I want** the browser offered only credentials for this origin, **so that** sign-in is one tap.
**Acceptance Criteria**:
- `allowCredentials` contains only credentials of the serving RP ID.
  - *Given* credentials `c1` (`RPID:"app.example.test"`) and `c2` (`RPID:""`, LAN), *When* `BeginLogin` is served on `Host: app.example.test`, *Then* `allowCredentials` lists only `c1`'s ID.
- Legacy credentials still work on their own listener.
  - *Given* the same store, *When* `BeginLogin` is served on the `:8444` instance, *Then* `c2` is listed and `c1` is not.
- Hiding is not the only defense.
  - *Given* `c2` (a LAN credential) presented in a login response on the proxy origin, *When* `FinishLogin` runs, *Then* it fails on the rpIdHash check.
**Files**: `server/auth/webauthn.go`, `server/auth/store.go`, tests

##### Task 2.2.4a: Filter, store accessor and rpIdHash test (M)
- Files: `server/auth/webauthn.go`, `store.go`, tests

### Epic 2.3: Passkey UI on the proxy origin

**Goal**: Two-click registration for a signed-in user and one-tap sign-in later, with specific error messages.

#### Story 2.3.1: Register a passkey for this address (Account page)
**As a** token-signed-in owner, **I want** to add a passkey for this address, **so that** I can skip the CLI next time.
**Acceptance Criteria**:
- The action appears only for a signed-in session when `login_methods` includes `passkey` (flag on).
  - *Given* status `authenticated:true`, `method:"local_code"`, `login_methods:["local_code","passkey"]`, *When* `/account` renders, *Then* a button "Add a passkey for app.example.test" is present; with `login_methods:["local_code"]` it is absent.
- The dialog names the origin and the session consequence.
  - *Given* the button is pressed, *Then* the dialog text states the passkey works only at `app.example.test`, lasts as long as it is kept, and can be removed from this page.
- Browser failures map to specific messages.
  - *Given* `startRegistration` throws `NotAllowedError`, *Then* "Cancelled, try again" with no red error box; *Given* it throws `SecurityError`, *Then* "This address cannot use passkeys (the browser rejected the site name)"; *Given* the server returns 400 origin mismatch, *Then* "This origin is not enabled for passkeys".
**Files**: `web-app/src/app/account/page.tsx`, `web-app/src/app/account/AddProxyPasskey.tsx` (new), `web-app/src/lib/auth/passkey.ts`, tests

##### Task 2.3.1a: Component, error mapping, page integration (M)
- Imports from `@/lib/nav`; `// +feature:` marker; `make registry-generate`.
- Files: `AddProxyPasskey.tsx`, `account/page.tsx`, `passkey.ts`, tests

#### Story 2.3.2: Passkey sign-in on the login page when offered
**As a** returning owner, **I want** one-tap passkey sign-in on the login page, **so that** the CLI is only the fallback.
**Acceptance Criteria**:
- Both methods render when both are offered, and the code path always remains.
  - *Given* `login_methods:["local_code","passkey"]`, *When* `/login` renders, *Then* a "Sign in with passkey" button and the sign-in steps are both present.
- Passkey failure falls back to the command.
  - *Given* `loginWithPasskey` rejects with `NotAllowedError`, *Then* the steps remain visible with the note "Passkey did not work. Use the command instead."
- Insecure or unsupported browsers hide the passkey button.
  - *Given* `window.isSecureContext` false or `PublicKeyCredential` undefined, *Then* no passkey button renders and the page explains "Passkeys need HTTPS and a passkey-capable browser".
**Files**: `web-app/src/app/login/page.tsx`, `SignInSteps.tsx`, tests

##### Task 2.3.2a: Passkey button and fallback (S)
- Files: `login/page.tsx`, `SignInSteps.tsx`, tests

#### Story 2.3.3: Per-origin credential list
**As an** owner, **I want** each passkey labeled with its address, **so that** I do not delete the wrong one.
**Acceptance Criteria**:
- The list shows the origin and revoking one origin leaves others.
  - *Given* credentials `c1` (`rp_id: app.example.test`) and `c2` (no `rp_id`), *When* `/account` lists them, *Then* `c1` shows "app.example.test" and `c2` shows "Older passkey (address not recorded)"; *When* `c1` is revoked, *Then* `c2` is still listed and the current session is not revoked.
- Zero credentials and removal in flight (UX-71, UX-72).
  - *Given* flag on and no stored credentials, *Then* the list area shows "No passkeys yet. Add one for this address above." (no empty `<ul>`); *Given* Remove is pressed, *Then* the button reads "Removing..." with `aria-disabled`, the row stays until the server confirms, a double activation sends one request, success removes the row and announces in a `role=status` region, and failure keeps the row, re-enables the button and shows a `role=alert` "Couldn't remove the passkey. Try again."
- The last-passkey warning mentions the recovery path.
  - *Given* only `c1` remains, *When* revoke is pressed, *Then* the warning says all sessions end and you can sign in again with the command.
**Files**: `web-app/src/app/account/page.tsx`, `server/auth/handlers.go` (credential list JSON adds `rp_id`), tests

##### Task 2.3.3a: Server list field and UI label (S)
- Files: `server/auth/handlers.go`, `account/page.tsx`, tests

### Epic 2.4: Phase 2 verification and docs

#### Story 2.4.1: Automated passkey flow coverage
**As a** maintainer, **I want** the registration and login flow tested without a real proxy, **so that** only the proxy-specific facts rest on the owner.
**Acceptance Criteria**:
- A Playwright spec with a virtual authenticator registers and signs in on a flag-on server (INFERRED feasible; confirmed by the task's first step: does the harness give a secure-context origin whose host is a trusted proxy host?).
  - *Given* a flag-on token-mode server reachable at a secure-context origin and a CDP `WebAuthn.addVirtualAuthenticator`, *When* the spec signs in by code, adds a passkey, signs out and signs in with the passkey, *Then* the header chip shows "Passkey"; if the harness cannot give a secure origin with a trusted-proxy-shaped host (including the harness blockers recorded in ADR-005), the criterion is met by the Task 2.1.1a unit test plus Jest component tests and the limitation is recorded in the PR.
**Files**: `tests/e2e/auth-passkey-proxy.spec.ts` (new), `tests/e2e/helpers/test-server.ts`

##### Task 2.4.1a: Virtual-authenticator spec or recorded fallback (L)
- Files: the spec, helper

#### Story 2.4.2: Docs and owner checklist
**As an** owner, **I want** a checklist for the real proxy, **so that** the flag is flipped on evidence.
**Acceptance Criteria**:
- The how-to documents the flag, prerequisites (proxy preserves `Host`, host in `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS`, HTTPS), the topology note (token-only works without `--remote-access`; remote-on reuses the existing handler), the behavior change with remote access on and the flag on (plain `localhost:8543` no longer accepts a setup token for the first passkey; only `:8444` does), the checklist and rollback.
  - *Given* `docs/how-to/sign-in-through-a-trusted-proxy.md`, *When* read, *Then* a section "Enable passkeys on the proxy address" lists the flag, the three prerequisites, the loopback setup-token note, a pass/fail checklist (register, sign out, passkey sign-in, revoke) and "set `passkey_proxy_enabled` to false to roll back"; no company hostnames.
**Files**: `docs/how-to/sign-in-through-a-trusted-proxy.md`, `docs/reference/` flag listing if one exists

##### Task 2.4.2a: Docs section and checklist (S)
- Files: the how-to

---

## Phase 3: Independent review and ship

### Epic 3.1: Review rounds (two per phase, before merge)

#### Story 3.1.1: Phase 1 review (PR A stack and PR B stack)
**As an** owner, **I want** two independent adversarial rounds on each Phase 1 PR, **so that** auth defects are caught before merge.
**Acceptance Criteria**:
- Round 1: fresh reviewers (security, UX/a11y, test-quality) read each diff, not the plan's conclusions; BLOCKER/CRITICAL findings fixed.
  - *Given* the A1 to A3 and B1 to B3 diffs, *When* round 1 completes, *Then* a findings list exists per PR with each BLOCKER/CRITICAL either fixed (commit referenced) or escalated to the owner.
- Round 2 is scoped to previously blocked items plus any new code; stop when remaining findings are owner decisions or polish.
  - *Given* round 1 fixes, *When* round 2 runs on the delta, *Then* it reports zero open BLOCKER/CRITICAL or lists them as owner decisions.
- PR A is reviewed as the stack A1, A2, A3 and PR B as B1, B2, B3, each against its own diff; round 1 assigns a security reviewer lens to Tasks 1.1.5c and 1.1.7a specifically (the credential read path for the whole listener: empty, duplicate, whitespace and wrong-case `cs_auth` values), and the docs/tests hostname check (Task 1.4.3b) is a reviewer checklist line.
  - *Given* the A3 diff, *When* round 1 completes, *Then* the findings list has a section on the `middleware.Auth` credential read path with a verdict per table-test case from Story 1.1.7.
- Merge gates: `make ready` green, jest and e2e green, PRs opened ready-for-review (repo default); the B stack also needs the owner's checklist result (Task 1.4.3c) recorded in the B3 description before B1 merges.
  - *Given* each branch, *When* `make ready` and `cd web-app && bunx jest --no-coverage` run, *Then* both exit 0 and output is attached to the PR.
  - *Given* the known open bugs BUG-053, BUG-079 and BUG-083, *When* Task 3.1.1e runs before the gates, *Then* each has a recorded status on current origin/main (fixed in this stack, or pre-existing with failing test names listed), so a red full-suite run is attributable and no flake is silently deferred.
**Files**: PR descriptions only

##### Task 3.1.1a: Review round 1 on PR A (stack A1 to A3) (M)
##### Task 3.1.1b: Review round 1 on PR B (stack B1 to B3) (M)
##### Task 3.1.1c: Repair pass (M)
##### Task 3.1.1d: Review round 2 on the delta (S)
##### Task 3.1.1e: Verify gates, open PRs (S)
- Before the gates, triage the known open full-suite bugs against current origin/main (`docs/bugs/open/`): BUG-053 (`BUG-053-sessiondetail-embedded-and-backlogemptystate-jest-failures.md`), BUG-079 (`BUG-079-jest-full-suite-only-failures-stuckitem-websocket-terminal-backlogdetail.md` and `BUG-079-autonomousdriver-idle-timer-race-under-full-suite.md`), BUG-083 (`BUG-083-server-services-flaky-under-full-suite-parallel-load.md`), and any other Go full-suite flake the run surfaces. For each, run the full suite on a clean origin/main checkout (full `cd web-app && bunx jest --no-coverage`; `make test` for Go) and record: still reproduces (fix it in this task per `fix-flaky-tests-dont-defer`, or record it as pre-existing with the bug link and the exact failing test names so the gate output can be compared), or no longer reproduces (note it). A gate failure only counts as pre-existing if its test name is on that recorded list; anything else blocks the PR.

#### Story 3.1.2: Phase 2 review
**As an** owner, **I want** the same two rounds on Phase 2 with a security focus on bootstrap takeover and RP ID handling, **so that** the flag can be flipped on evidence.
**Acceptance Criteria**:
- The reviewers are told to attack: setup-token bootstrap on both listeners, spoofed `Host`/`X-Forwarded-Host`, RP ID parent-domain choice, TTL, cross-origin POSTs.
  - *Given* the Phase 2 diff, *When* round 1 and round 2 complete, *Then* each of the five attack lines has a recorded verdict with a test reference or an owner-accepted risk.
**Files**: PR description only

##### Task 3.1.2a: Review round 1 (M)
##### Task 3.1.2b: Repair pass (M)
##### Task 3.1.2c: Review round 2 on the delta and gates (S)

---

## Effort estimate

Basis: bands and weights INFERRED (`ESTIMATION.md`); recalibrate after the first implementer run. Class tokens used for sums: XS 20k, S 55k, M 130k, L 220k (L added in this repair for the tasks the adversarial review named as multi-file; INFERRED at about 1.7x M). Assumed output share 12% for implementation, 7% for review. CU is about 0.93 per raw token at a 70% cache-read mix (INFERRED: `0.88*(0.3*1+0.7*0.1)+0.12*5`); review rows use about 0.6.

| Story | Tasks | Class mix | Raw tokens (tasks only) | CU (before multiplier) | Wall-clock blocker |
|---|---|---|---|---|---|
| 0.1.1 | 1 | XS | 20k | 0.02M | none (fast-forward) |
| 1.1.0 | 3 | S, M, XS | 205k | 0.19M | 1.1.0b resized S to M (six files) |
| 1.1.1 | 2 | S, S | 110k | 0.10M | |
| 1.1.2 | 1 | L | 220k | 0.20M | |
| 1.1.3 | 4 | M, S, S, S | 295k | 0.27M | 1.1.3d header path hint added |
| 1.1.4 | 3 | M, M, M | 390k | 0.36M | 1.1.4c grew: `remoteRouteOptions` helper, the `main.go` call-site line and its test |
| 1.1.5 | 4 | S, S, S, M | 295k | 0.27M | |
| 1.1.6 | 2 | M, S | 185k | 0.17M | |
| 1.1.7 | 3 | M, S, S | 240k | 0.22M | 1.1.7c characterization tests added |
| 1.2.1 | 3 | S, S, S | 165k | 0.15M | 1.2.1c socket-close registry added |
| 1.2.2 | 4 | S, L, M, S | 460k | 0.43M | |
| 1.2.3 | 3 | M, M, XS | 280k | 0.26M | 1.2.3c shrank to the reload only |
| 1.3.1 | 3 | M, L, XS | 370k | 0.34M | owner answer on command prefix (default provided) |
| 1.3.2 | 2 | M, M | 260k | 0.24M | |
| 1.3.3 | 1 | S | 55k | 0.05M | |
| 1.3.4 | 3 | S, L, M | 405k | 0.38M | 1.3.4c resized S to M (live-region, dead-end and token-contrast tests) |
| 1.3.5 | 1 | S | 55k | 0.05M | |
| 1.4.1 | 1 | M | 130k | 0.12M | |
| 1.4.2 | 2 | XS, L | 240k | 0.22M | e2e CI cycle |
| 1.4.3 | 3 | S, XS, XS | 95k | 0.09M | 1.4.3c owner checklist (eight checks) is a merge gate for the B stack (owner browser, screen reader, phone) |
| **Phase 0 + 1 subtotal** | 49 (1 + 48) | | 4,475k | 4.16M | |
| 2.1.1 | 2 | S, XS | 75k | 0.07M | owner probe (2.1.1b, early) and real-proxy check |
| 2.2.1 | 1 | M | 130k | 0.12M | gated on 2.1.1 owner check |
| 2.2.2 | 2 | M, M | 260k | 0.24M | |
| 2.2.3 | 3 | L, S, M | 405k | 0.38M | **new row**: token-only stack, remote-on reuse, composition test (the wiring the first plan hid in "mount routes") |
| 2.2.4 | 1 | M | 130k | 0.12M | |
| 2.3.1 | 1 | M | 130k | 0.12M | |
| 2.3.2 | 1 | S | 55k | 0.05M | |
| 2.3.3 | 1 | S | 55k | 0.05M | |
| 2.4.1 | 1 | L | 220k | 0.20M | |
| 2.4.2 | 1 | S | 55k | 0.05M | owner flips flag after checklist |
| **Phase 2 subtotal** | 14 | | 1,515k | 1.41M | |
| 3.1.1 | 5 | M, M, M, S, S | 500k | 0.30M | PR CI and human review latency (two PRs) |
| 3.1.2 | 3 | M, M, S | 315k | 0.19M | PR CI and human review latency |

Per-row CU is raw tokens x 0.93, rounded to 0.01M, so the rounded rows sum to 4.13M for Phase 0 + 1 while the subtotal is computed from raw tokens.

Arithmetic (shown, not hidden):
- Raw, Phase 0 + 1: 20 + 205 + 110 + 220 + 295 + 390 + 295 + 185 + 240 + 165 + 460 + 280 + 370 + 260 + 55 + 405 + 55 + 130 + 240 + 95 = 4,475k. CU: 4,475k x 0.93 = 4,162k = 4.16M.
- Raw, Phase 2: 75 + 130 + 260 + 405 + 130 + 130 + 55 + 55 + 220 + 55 = 1,515k. CU: 1,515k x 0.93 = 1,409k = 1.41M.
- Implementation CU: 4,162k + 1,409k = 5,571k = 5.57M. Verification multiplier x1.75 (per-story spec-compliance and code-quality review, `6-verify` layers, CI reruns): 5,571k x 1.75 = 9,749k = 9.75M.
- Reviews (not multiplied): (500k + 315k) x 0.6 = 489k = 0.49M.
- Total: 9.75M + 0.49M = 10.24M CU (the first plan said 6.2M and the second 9.75M; repair 3 reached 9.99M with four small tasks (1.1.3d, 1.1.7c, 1.4.3c, 2.1.1b); repair 4 (triad iteration 1) resized Tasks 1.1.0b and 1.3.4c from S to M for +0.25M; no task was added; the change is the heavier task classes, the new Epic 1.1.0/1.1.7 stories, 1.1.5d, 1.2.2d, 1.3.4c, 1.3.2b and Phase 2 stack wiring). Size band: Large (3-15M), unchanged band. Proceeding on full scope as the owner prefers (informational, not a gate).

Task count: 71 task headings = 1 (Phase 0) + 48 (Phase 1) + 14 (Phase 2) + 8 (review tasks), recounted with `grep -c '^##### Task'` at the end of repair pass 3. Repair 4 added no task headings (recount: 71). Phase 1 splits into PR A as a stack of three and PR B as a stack of three: PR A = A1 (10 tasks) + A2 (5) + A3 (8) = 23 tasks (Epic 1.1 plus Story 1.4.1); PR B = B1 (Epic 1.2, 10 tasks) + B2 (Epic 1.3, 10) + B3 (Stories 1.4.2 and 1.4.3, 5) = 25 tasks.

**Critical path in agent waves**:
- Wave 1: 0.1.1a (serial; `git merge --ff-only origin/main`).
- Wave 2: 1.1.0a | 1.1.0b | 1.1.0c (disjoint files) | 1.2.1a, 1.2.1b, 1.2.1c (disjoint files; 1.2.1c must finish before wave 4) | 1.4.2a (one-command check) | 2.1.1b (owner probe, no code, so the Phase 2 feasibility answer exists early).
- Wave 3: 1.1.1 (serial; refactor-first on `handlers.go`) | 1.2.2a (client clock) | 1.3.1a (command builder; no server dependency).
- Wave 4: 1.1.2 (server session, one commit, needs 1.1.0a) | 1.2.2b (needs 1.2.1c and 1.2.2a), 1.2.2c.
- Wave 5: 1.1.3 including 1.1.3d (server, PR A1) | 1.2.3a, 1.2.3b (after 1.2.2) | 1.3.2a.
- Wave 6: 1.1.4 (serial on `localtoken.go`, `local_auth.go`, and the `main.go:1497` line; needs 1.1.0b, 1.1.0c) | 1.3.1b (needs 1.2.1b, 1.2.2 and 1.2.3a from wave 5) | 1.3.2b | 1.3.3a (needs 1.3.2a) | 1.2.2d, 1.2.3c (need 1.2.3b).
- Wave 7: 1.1.5a, 1.1.5b (PR A2), then serial on server files for PR A3: 1.1.7c first, then 1.1.5c, 1.1.5d, 1.1.7a, 1.1.7b (the `middleware.Auth` changes land only here, after their characterization tests) | 1.3.4a, 1.3.4b, 1.3.4c (need 1.2.3 and 1.3.1).
- Wave 8: 1.1.6 (after 1.1.4, 1.1.5, 1.1.7) | 1.3.5.
- Wave 9: 1.4.1 (PR A3) | 1.4.2b, 1.4.3a, 1.4.3b, 1.4.3c (PR B3; the owner's run of 1.4.3c on the B3 head gates the merge of B1 to B3).
- Wave 10-11: review round 1 on A1 to A3 and B1 to B3, repair, round 2, merge A1, A2, A3 in order, then B1, B2, B3 in order once the owner's checklist result is in the B3 description.
- Phase 2: wave 12 (2.1.1a; builds on the 2.1.1b probe from wave 2) -> owner check -> wave 13 (2.2.1) -> 14 (2.2.2) -> 15 (2.2.3, 2.2.4 parallel, then 2.3.x parallel) -> 16 (2.4.x) -> review waves. Server tasks in Phase 2 serialize on `webauthn.go`/`handlers.go`; 2.2.2a and 2.2.3a both edit `local_auth.go` and run in different waves.

**Overrun checkpoint (25%, kept)**: if cumulative spend exceeds the table value by more than 25% for the stories completed, pause and report the delta and cause. Phase 0 + 1: more than 4.16M x 1.25 = 5.20M CU before the multiplier on completed stories (equivalent to 5.20M x 1.75 = 9.10M with the multiplier). Phase 2: more than 1.41M x 1.25 = 1.76M before the multiplier (3.08M with it). Informational, not an invitation to cut.

**Wall-clock blockers** (owners):
- Owner answers: command prefix default (repo owner; Task 1.3.1a), Phase 2 go/no-go after the real-proxy check (repo owner).
- Real-proxy browser verification (Host preserved, cookie `Secure`, passkey ceremony): needs the owner's signed-in browser; agents cannot pass the proxy sign-in (repo owner; Tasks 2.1.1b, 2.1.1 and 2.4.2a; in Phase 1, Task 1.4.3c is the sign-in, sign-out, expiry, screen-reader and phone check and a merge gate for the B stack).
- PR CI cycles, including the e2e job (CI).
- Human review latency on the PRs (repo owner).

---

## Constraint checklist (from `CLAUDE.md` and requirements, mapped to tasks)

| Constraint | Where enforced |
|---|---|
| e2e: `// @feature` header, no `waitForTimeout`, ARIA/`data-testid` locators; pool `baseUrl()` rule | Story 1.4.2 AC (documented two-file exception, ADR-005), Story 2.4.1 |
| `route-meta.ts` rows for new pages | Task 1.3.1c (no new page; `/login` row re-checked), Phase 2 adds no page |
| Navigation via `@/lib/nav` | Tasks 1.2.3a (adds `assignLocation`), 1.2.3b, 1.3.2a, 2.3.1a; Jest mocks spread `impl.memory` |
| `make registry-generate` | Tasks 1.3.2b, 1.3.4b, 2.3.1a, 1.4.3b |
| `make gazelle` | Tasks 1.1.0b, 1.1.1b, 1.1.4c, 1.1.6a, 2.2.3c, 1.4.3b |
| New Go tests parallel | All Go test tasks; Story 1.4.1 forbids `t.Setenv` for hosts; Story 1.1.0 removes the sleep temptation with an injected clock |
| `gochecknoglobals`, depguard layering | Tasks 1.1.0b (depguard), 1.1.6a (no globals) |
| Jest fake timers for countdown | Tasks 1.2.2a, 1.3.4a |
| New `AuthContext` fields optional; nine suites mock it; full jest gate | Story 1.2.2 AC, Tasks 1.2.2c, 1.3.4b |
| Docs under `docs/how-to` / `docs/reference` | Story 1.4.3, 2.4.2 |
| No company hostnames in public repo | Story 1.4.3 ACs and Task 1.4.3b guard-pattern check; tests use `example.test` hosts; the header hint is a home-relative path |
| Independent review rounds before merge | Epic 3.1 |
| No lasting type aliases; one cluster per change | `SessionMethod`/`AuthMethod` are new types, not aliases; no import-path moves |
| Duplication gates (`dupl`, `jscpd`) | Task 1.4.3b runs `make ready-duplication-gate-web`; `make ready` in Story 3.1.1; shared presentational piece in Task 1.3.3a avoids copy |
| Shell-injection safety of the copyable command | Task 1.3.1a, ADR-006 |

## Review dispositions

Sources: `implementation/architecture-review.md` (B1, C1-C9, R1, R2, nitpicks N1-N5) and `implementation/adversarial-review.md` (two blockers, concerns, re-review C1-C5, minors). Every BLOCKER is resolved. Declined or partly declined items:

| Item | Disposition | Why |
|---|---|---|
| Adversarial concern: add Bearer/`LocalValidator` to `httpHandlers` so a raw-token cookie reports authenticated in the remote-on topology | Declined; pinned by an AC instead (Story 1.1.3, ADR-001 decision 6) | No flow mints a raw-token cookie (hand-set only); wiring a validator through `initRemoteAuth` adds a seam for no user-visible case; Bearer callers are unaffected |
| Architecture C5 alternative: Bazel/`gochecknoglobals`-exempt package vars | Declined | Injected `authMetrics` is simpler and testable with a manual reader |
| Architecture nitpick: per-listener `login_methods` | Declined | The mux is shared, so it cannot differ per listener; recorded in ADR-001 decision 5 |
| Adversarial: shared `safeNextPath` vector file read by both Go and Jest | Partly declined | A cross-directory fixture breaks Bazel `data` scoping and gazelle; the two test tables are copies, each pointing at its twin, reviewed in round 1 |
| Adversarial: `__Host-` cookie rename | Declined (follow-up) | Invalidates live cookies and needs `Secure` everywhere; the multi-cookie read and revoke-all in Story 1.1.7 is the cheap mitigation |
| Adversarial: parent-domain `cs_auth` cookie cannot be cleared on logout | Accepted limitation | The value is revoked server-side so it is dead; documented in ADR-002 decision 7 |
| UX: `rate_limited` variant | Decided: dropped | No limiter exists on the exchange; folded into invalid-code copy (ux.md S2, UX-14) |
| Adversarial size concern: consider two PRs | Adopted as two PRs; PR A later split into a stack of three (pass 3) and PR B into a stack of three (repair 4) | Risk Control and Story 3.1.1 |
| Architecture C1(c): drop the in-handler Origin check | Partly adopted | Kept as a same-origin compare (defense in depth, unit-testable 403) rather than removing it, since `HostGuard` is a separate layer |
| UX ADDITIONs: draft-loss hint on Sign out, "more tab dot" | Decided out (repair 4; both optional in ux.md) | The hint needs the Omnibar's draft state across a component boundary for an informational line; the banner already covers phone warnings, so the dot adds a second signal. The nav Account link and the collapse bar ADDITIONs are decided in (Tasks 1.3.2b, 1.3.4c) |
| Pass 2, architecture N1: `server/auth !server` line in `boundaries.txt` | Adopted in a corrected form | The check prefix-matches over `go list -deps` including the package itself, so `!server` would always fail; the lines are `server/auth !server/services` and `server/middleware !server/auth`, and the parent import stays a depguard-only gate (Task 1.1.0b) |
| Pass 2, adversarial minor 5: failing-compile test for `AuthMethod("token")` | Replaced by a type-level guarantee | A test cannot assert non-compilation; the doc comment and the two distinct types carry it (Story 1.1.2) |
| Pass 2, adversarial minor 4: `safeNextPath` tightening for `/login#x`, `/login%23x` | Accepted, documented in ADR-006 | They cannot loop; listed so a later tightening is deliberate |
| Pass 2, adversarial minor 1: quote the placeholder | Declined in favor of a bare metacharacter-free word `WORKSPACE_NAME` | Quoting would still run a command against a workspace literally named that; a bare word fails safely, needs no escaping, and is visibly a placeholder (ADR-006 decision 1) |
| Pass 2, `CDPViewer.tsx` and other streams on sign-out | Not registered with the socket-close registry | They end on the post-logout navigation; the how-to says which streams close early (Task 1.4.3a) |
| Pass 3, pre-mortem #1 (hard-coded header path) | Adopted: server-provided home-relative hint (ADR-001 decision 8, Task 1.1.3d); open question reclassified as blocking | A binary subcommand (the `--open-url` precedent) was considered and not chosen: it needs the binary on the workspace PATH and adds a second command surface |
| Pass 3, pre-mortem #2 to #7 and validation gaps | Adopted as tasks and acceptance criteria (see Creative pass, repair 3) | Every prevention has a task or AC hook; none declined |
| Pass 3, ordering nit: Story 1.1.6 listed after 1.1.7 | Not renumbered; an execution-order note was added to Epic 1.1 | Renumbering would break every cross-reference (ADRs, ux.md, validation.md, this table) with no behavior change |
| Pass 3, ordering nit: 2.2.3 and 2.2.4 parallel versus chained | Graph corrected: both follow 2.2.2 and run in parallel (disjoint files) | |
| Pass 3, pre-mortem #5 "middleware change last" | Confined to A3, but Story 1.1.6 follows it inside A3 | Metrics must count the final revoke call sites, which Task 1.1.7a changes |

## Appendix: facts closed at repair (2026-11-25)

1. Does `HostGuard` accept `Origin: https://<TrustedProxyHost>` on POSTs? **VERIFIED yes.** `HostGuard` is `server/middleware/hostguard.go:26`; `guardOrigins()` adds `https://<host>` for each trusted host (`server/trusted_proxy_hosts.go:76-82`), wired as `AllowedOrigins` at `server/server.go:2126`; trusted hosts are also `AllowedHosts` at `server/server.go:2127`. The local chain applies it to every route (`server/guarded_procedures.go`). Closed by `git show origin/main:<path>`.
2. Is there a `server`-package predicate for "is a trusted proxy host"? **VERIFIED no.** Only unexported `Server.trustedProxyHostList` exists (`server/trusted_proxy_hosts.go:56`); `local_auth.go` is `package main`. Task 1.1.0b adds the exported lazy accessor `IsTrustedProxyHost`; a forwarded-proto rule usable for `Secure` is defined in ADR-002 decision 2 (`X-Forwarded-Proto: https` honored only on a trusted host).
3. Is Story 0.1.1 a rebase? **VERIFIED no, a fast-forward.** `git log --oneline origin/main..HEAD | wc -l` prints 0 and `git rev-list --count HEAD..origin/main` prints 498.
4. Listener model (ADR-004): `StartRemote` shares `srv.Mux()` (its doc comment says "sharing the same route mux"), `RegisterRoutes` runs once from `initRemoteAuth` (`main.go:1497`) only when `remoteAccessFlag || cfg.PasskeyEnabled` (`main.go:543`); `:8543` is stamped `ListenerLocal` (`server/guarded_procedures.go:137`) and `:8444` `ListenerRemote` (`server/server.go:2148`). VERIFIED by reading.

### Implementation deviations (PR A1, #1897)

- Option names are paired (`WithListener`/`WithLoginListener`, `WithHeaderHint`/`WithLoginHeaderHint`); `Authenticator` returns `AuthInfo`; the depguard entry is `server$` (a bare package entry prefix-matches `server/middleware`); `cookieAttrs` stands in for `CookiePolicy` until Task 1.1.4b; `LocalLogin.status` accepts a Bearer token for `authenticated` (no method or expiry); the `server` scoping budget rose by 27 LOC.

### Implementation deviations (PRs A2 #1898, A3 #1899, B1 #1905)

- **A2**: extra predicate options `WithTrustedProxyHost`/`WithLoginTrustedProxyHost` and `WithLoginAllowedOrigin` (logout Origin check is `LocalLogin`-only); `main.go` moved the inline option block into `remoteRouteOptions(srv, requireLocalAuth)` (call-site line plus the removed block); the exchange failure redirect omits `next` when it is `/`; the real `Start`/`StartRemote` chain tests live in package `server` (the chains are unexported). The Task 1.1.4c clause "an unstamped `:8444`-shaped begin-registration request still reaches setup-token registration" moves to Phase 2 with the gate (Task 2.2.2a).
- **A3**: Task 1.1.5d adds no redaction because otelhttp v0.70.0 never records the query; `instrumentHTTP` (`server/telemetry_redact.go`) plus `TestTelemetryRedact_*` pin that. The middleware keeps its own `safeNextPath` copy (layering), guarded by `server/safenext_drift_test.go`. Metrics options are `WithMetrics`, `WithLoginMetrics`, `WithRouteMetrics`. Cookie lookups are capped at 32 distinct values in both `server/auth` and `server/middleware`; `getAuthToken` falls through to a valid Bearer; remote logout revokes the Bearer, `LocalLogin` logout never does. `TestAuthMetrics_ShouldCountPasskeyLogin_When_FinishLoginSucceeds` is omitted (no WebAuthn test authenticator).
- **B1**: the context exposes camelCase fields while `getAuthStatus` returns the raw snake_case shape; the 1 Hz clock lives in `SessionClockProvider`/`useSessionClockValue` (not in `AuthContext`); `canCallApi` blocks on a status error only until the first successful load (`hasLoaded`); the signing-out flag lives in `authEvents`; `assignLocation` guards its target to same-origin paths; `reloadAfterReauth` and `useSessionClockValue` get their production consumers in B2. A plain local server with auth off now serves a JSON `/auth/status` (`RegisterAuthDisabledStatusRoute`), because B1's strict client treats a non-JSON status as an error.

### Implementation deviations (PRs B2 #1907, B3 #1936)

- **B2**: the session-expired overlay is `inert` while open (as `design/ux.md` S8 says; the plan said not inert); sign-out uses B1's `AuthContext.logout` hard navigation, not `router.replace`; the account nav link hides from 1100 px; the mint command assumes `http://localhost:8543`. The auth UI is lazy-loaded (`SessionClockDriver`, `ExpiryWatcher`, `SessionExpiredDialog`) to stay inside the initial-JS gate; the total-JS tolerance in `web-app/build/budgets.json` was raised to 49152 B by owner decision.
- **B3**: Task 1.4.2a result: `--test-mode` honors `require_local_auth` (`/api/ping` 401; anonymous `/auth/status` reports `login_methods:["local_code"]`), so the ADR-005 fallback was not needed. The six `auth:*` registry features needed docs-coverage sidecars; the hand-written website page lives under `guides/`, not generated `help/`.
- **Task 1.4.3c (real-proxy checklist) was waived** by the owner for the Phase 1 stack ("merge on green CI"); it was not run. The Phase 2 checklist did run (below), which exercises the same proxy path for sign-in and sign-out.

### Implementation deviations (Phase 2, PR #1971)

- Proxy RP IDs match by exact host (never suffix); `RegisterOrigin` also refuses duplicates and collisions with LAN RP IDs. Sessions carry `rp_id` as well as credentials, and `liveSession` binds a proxy-stamped session to its host on the privileged routes. Revoking the last credential ends only that RP's sessions.
- Ceremonies are bound to the RP they began on (`TakeCeremony(key, kind, rpID)`); the finish paths also require `UserVerified` on proxy RPs. Origin checks use `originAllowedFor`.
- `passkeyProxyOn` is read once in `setupLocalAuth`; `needsRemoteBootstrap` replaces the setup-token check in `main.go`. Trailing-dot hosts are normalised in `proxyLookupKey`, `IsTrustedProxyHost` and `proxyRPIDOf`.
- Deferred (listed in #1971): a proxy-class session is still accepted on `:8444` for plain authentication; anonymous `/auth/status` still exposes `has_credentials` and `setup_active`; a rollback to a binary without `rp_id` loses the field; Bun dev-server origins are not auto-allowed.

### Phase 2 owner result (2026-12-04)

Reported by the owner (not independently verified): run on a dev workspace behind the real proxy with `passkey_proxy_enabled` on: register, sign out, passkey sign-in, revoke (including last-credential) and Safari on iOS all passed. The ADR-004 probe also passed (2026-12-03). Merged as #1971 (merge commit `baf10cea9`, last fix `208cd2c9b`).

