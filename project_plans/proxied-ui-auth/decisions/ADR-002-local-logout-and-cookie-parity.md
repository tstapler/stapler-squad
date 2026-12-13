# ADR-002: `POST /auth/logout` for token mode, one cookie builder with a policy per cookie kind, trusted-proxy `Secure`

**Status**: Proposed (revised after architecture and adversarial review, 2026-11-25)
**Date**: 2026-11-25
**Feature**: proxied-ui-auth

## Context

Passkey routes have `POST /auth/logout` (`handlers.go` `logout`: revoke, then clear with `Secure:true, SameSite=Strict`). `RegisterLocalLoginRoutes` has none, so token mode cannot sign out. The local-login cookie is `Lax` and `Secure` only when `r.TLS != nil`, which is false behind a TLS-terminating proxy. `HostGuard` (`server/middleware/hostguard.go`) runs on every local-listener route and already rejects a foreign or `null` `Origin`; `guardOrigins()` adds `https://<TrustedProxyHost>` (`server/trusted_proxy_hosts.go:76-82`, wired at `server/server.go:2126`), so `Origin: https://<proxy host>` passes (VERIFIED on `origin/main`). `middleware.Auth` exempts `/auth/`, so a logout handler must self-authenticate by only touching its own presented token. Because the mux is shared, `httpHandlers.logout` (hardcoded `Secure`, `Strict`) also serves `:8543` whenever remote access is on.

## Decision

1. Extract `revokeAndClearCookie(w, r, sm, policy)` from `httpHandlers.logout` (behavior-preserving, characterization tests first, run with `r.TLS` set) and a single cookie builder used for set and clear.
2. `SessionCookieAttrs` takes a policy, chosen per request:

   | Policy | Used by | `Secure` | `SameSite` |
   |---|---|---|---|
   | `LocalCode` | token-mode exchange and logout, and any request not stamped remote | `r.TLS != nil` or (trusted proxy host and `X-Forwarded-Proto: https`) | `Lax` |
   | `PasskeyRemote` | `:8444` passkey login/logout (request stamped `remote`) | always true (unchanged) | `Strict` (unchanged) |
   | `PasskeyProxy` (Phase 2) | passkey login on a proxy origin | same rule as `LocalCode` | `Lax` |

   `httpHandlers.logout` therefore adopts the request-derived `Secure` rule when the request is not stamped remote, so the clear is not silently dropped by Safari on plain-HTTP loopback in the remote-on topology. `Lax` (not `Strict`) on the proxy origin is deliberate: MCP-returned UI links arrive as top-level navigations from external pages, and a `Strict` cookie is not sent on them, costing an extra bounce. CSRF on logout stays covered by POST-only, `HostGuard`'s Origin check and decision 4.
3. Register `POST /auth/logout` in `RegisterLocalLoginRoutes` under the same `withStatus` flag as `/auth/status`, so it never double-registers with `RegisterRoutes`.
4. Revoke server-side with `RevokeAuthSession`; idempotent 200 with or without a cookie; revokes only values presented as `cs_auth` cookies, never a Bearer token; a raw-token cookie is only cleared. Defense in depth on Origin: when present, the Origin must be in the server's allowed-origin set (`Server.IsAllowedOrigin`, a lazy wrapper over `guardOrigins()`, injected as `func(string) bool`), the same set `HostGuard` uses, so one allow-list decides. It is not compared with `r.Host`: a proxy that rewrites `Host` would make every Sign out a 403 while `HostGuard` admits the request.
5. The trusted-host predicate (used for the `Secure` decision) is a new exported accessor `func (s *Server) IsTrustedProxyHost(host string) bool`, next to `IsAllowedOrigin(origin string) bool` (decision 4) in `server/trusted_proxy_hosts.go`, a lazy closure over `trustedProxyHostList` (lowercased, port-stripped like `hostnameOf`) because tests and `main.go` set the list after construction. It is injected into `server/auth` as `func(string) bool`. The reason for injection is layering, not an import cycle (none exists today: no non-test file under `server/` imports `server/auth`): `server/auth` is a leaf that must not depend on its 2400-line parent. A depguard rule denying `github.com/tstapler/stapler-squad/server` from `**/server/auth/**` (modelled on `no_server_in_core`, `.golangci.yml:75`) enforces it.
6. Listener identity reaches `server/auth` as an injected `func(*http.Request) string` (`local`, `remote`, `unknown`), supplied by `local_auth.go`, which already imports `server/services/access`. `server/auth` does not import `access`, which avoids the `auth -> access -> middleware -> auth` cycle. `server/middleware` keeps its `"cs_auth"` literal; a test in package `server` asserts it equals `auth.AuthCookieName`.
7. **Cookie tossing.** All `cs_auth` cookies are read (`r.Cookies()`); status and middleware accept the first that validates; logout revokes every presented value and clears the host-only cookie. A parent-domain cookie cannot be cleared from this host, but it is revoked server-side so it is dead. `__Host-` is still a follow-up.
8. The derived `Secure` decision and its inputs (TLS, forwarded proto, trusted host) are logged once per exchange at debug level, without secrets, so a missing `X-Forwarded-Proto` is diagnosable.
9. The exchange redirect adds `Referrer-Policy: no-referrer` and revokes any session cookie already presented on the request (an old 12h session does not outlive a fresh sign-in).

## Alternatives rejected

- Clear the cookie only: leaves a stolen 12h cookie valid.
- Reuse passkey `logout` unchanged: wrong attributes for the local cookie and not registered when `withStatus` is false.
- `Secure` unconditionally: breaks the plain-HTTP loopback leg in Safari (INFERRED).
- Origin compared with `r.Host`: breaks when the proxy rewrites `Host` (pre-mortem #2); the shared allowed-origin set avoids it.
- `__Host-` cookie rename: defends against cookie tossing but invalidates live cookies and needs `Secure` everywhere; follow-up.

## Consequences

Signing out ends the stapler-squad session only; the workspace proxy session is unchanged, and the UI copy says so. Open streams keep their handshake auth until closed; the client closes its own sockets before navigating, and UI copy must not imply live streams end server-side.
