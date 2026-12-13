# ADR-001: Persist the auth method on sessions and build `/auth/status` in one place

**Status**: Proposed (revised after architecture and adversarial review, 2026-11-25)
**Date**: 2026-11-25
**Feature**: proxied-ui-auth

## Context

Token mode (`server/auth/localtoken.go`, `LocalLogin.status`) and passkey mode (`server/auth/handlers.go`, `httpHandlers.status`) each hand-build `/auth/status` and neither reports how the session was created or when it ends. The login page infers token mode from `has_credentials == false`, which is also the passkey first-run state, so token-mode visitors see a Register Passkey button that cannot work. When remote access is on, `httpHandlers.status` owns `/auth/status` on `:8543` too (`withStatus` is false), so a fix in `LocalLogin.status` alone misses that listener combination. Both listeners share one `SessionManager` (`local_auth.go`) and one `http.ServeMux` (`main.go:1497`, "accessible via both servers"), so the status route cannot differ per listener.

## Decision

1. **Two types, not one.** `SessionMethod` is the stored value: `local_code` | `passkey`, JSON `omitempty`; a missing or unrecognised string loads as the legacy zero value. `AuthMethod` is the status-level derived value: `local_code`, `passkey`, `token` (raw local token presented as a cookie, never stored, no expiry) and `unknown` (legacy row). `CreateAuthSessionTTL(ttl, SessionMethod)` cannot be given `token`. A test enumerates the constants (the `exhaustive` linter is disabled for `^server/`, so no compiler check exists).
2. `SessionInfo(token) (SessionInfo{Method, CreatedAt, ExpiresAt}, bool)` shares the lock with `ValidateAuthSession`. `SessionManager` gets an injectable clock (`WithClock`) first; all time reads go through it.
3. **One shared builder decorates; it does not unify the base keys.** A typed `SessionStatus` struct (embedded base booleans plus `omitempty` pointer fields for `method`, `expires_at`, `expires_in_seconds`; Go sorts map keys, so an "ordered map" is meaningless) is filled by a builder that takes a narrow consumer-side interface `Authenticate(token) (SessionInfo, ok bool)`. `LocalValidator` implements it (raw token maps to `token`), `SessionManager` implements it directly. Per handler, and unchanged: `LocalLogin.status` hardcodes `has_credentials:false`; `httpHandlers.status` reads the credential store and setup manager and keeps its loopback shortcut (`IsLocalhostRequest(r) && !requireLocalAuth` returns `auth_enabled:false, authenticated:true` with no `method`, no `expires_*`, and `login_methods:[]`).
4. **Cookie-only.** `method`, `expires_at` and `expires_in_seconds` are returned only when `authenticated` is true and the credential was a `cs_auth` cookie. A Bearer-presented session token authenticates but gets no method or expiry. When several `cs_auth` cookies are presented (cookie tossing), the first one that validates wins (see ADR-002 decision 7).
5. Additive keys only: the four existing booleans keep their meaning. `login_methods` is computed from what is mounted on the shared mux: `local_code` when `LocalLogin` is mounted or `requireLocalAuth` is true, `passkey` when `h.wa != nil`. With `h.wa != nil && requireLocalAuth` both appear. It is not per-listener, because the mux is shared. The login page keys off it and never off `has_credentials`.
6. **Known limitation, pinned by a test.** `httpHandlers` has no `LocalValidator`, so with remote access on a raw-token cookie reports `authenticated:false` on `/auth/status` even though `middleware.Auth(LocalValidator)` accepts it on `:8543`. Raw-token cookies are not minted by any flow (only hand-set), so this is accepted rather than wiring a validator through `initRemoteAuth`; Bearer callers are unaffected.
7. Every response carries `Cache-Control: no-store` and `Vary: Cookie`. The client counts down from `expires_in_seconds` anchored to its own monotonic clock; `expires_at` is display-only. An absent `login_methods` (old binary, cached JS) is treated by the UI as legacy passkey behavior.
8. **Header path hint.** `/auth/status` carries an optional `local_token_header_hint`: the path of the local token header file relative to `$HOME`, derived at wiring time from `localtoken.Path(config.GetConfigDir())` (`local_auth.go:37-43`), so `instances/<name>/` and `workspaces/<hash>/` modes are right by construction. It is emitted only when `local_code` is a login method and the path is under `$HOME`, contains no `..` and uses only `[A-Za-z0-9._/-]`; otherwise the key is omitted and the page falls back to the default path with a note. The login page builds the copyable command from it, allowlisted again client-side (ADR-006). It names a config path, not the home directory, and carries no token; anonymous callers see it, which is accepted because they already reached the login page through the proxy gate. Rejected: a hard-coded default path (wrong in instance and workspace modes, the pre-mortem's P1) and a binary subcommand that resolves the dir itself (needs the binary on the workspace PATH and adds a second command surface).

## Alternatives rejected

- Infer mode from `has_credentials`/`setup_active`: ambiguous; ADR-001 of `web-device-registration` rejected overloading these booleans for the same reason.
- Add fields only to `LocalLogin.status`: leaves the remote-access-plus-token listener combination without them.
- Absolute timestamp only: browser/server clock skew shows wrong time remaining.
- A separate `/auth/session` endpoint: a second request on every page load, against the single-cheap-request NFR.
- One `AuthMethod` type for stored and derived values: permits `CreateAuthSessionTTL(ttl, token)`.

## Consequences

Sessions file gains an optional field (old binaries ignore it; see Migration Plan). Anonymous callers learn the listener's login methods and the home-relative header path hint, which the login page needs and which are not secret.
