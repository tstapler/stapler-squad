# Build vs Buy: proxied-ui-auth

Evidence labels: VERIFIED = opened in repo this session; INFERRED = reasoned, not run.

## Repo facts

- go-webauthn is a direct dependency: `github.com/go-webauthn/webauthn v0.16.1` (`go.mod:32`). VERIFIED.
- `@simplewebauthn/browser ^13.3.0` is already in `web-app/package.json:86` and already imported by `web-app/src/lib/auth/passkey.ts` (`startRegistration`, `startAuthentication`). The "hand-written passkey.ts" is a thin fetch wrapper (184 lines) around that library, not a custom ceremony. VERIFIED.
- No session/cookie library (gorilla/sessions, scs) in go.mod. Sessions are the in-house `SessionManager` (`server/auth/session.go`, random hex tokens, disk-persisted, TTL, revoke). Constant-time compares already use `crypto/subtle` (`localtoken.go:36,150`, `invite.go:71,86`, `setup.go:198,209`). VERIFIED.
- Server WebAuthn handler (`server/auth/webauthn.go`) keeps one `webauthn.WebAuthn` per RPID, picks it from `r.Host` (`webauthnForHost`), registers new RPIDs on demand via `hostnameValidator` and builds origins with `originForHost`. VERIFIED.
- Registration is gated on "authenticated OR valid setup/invite token" (`handlers.go:136`, `:333-345`); `POST /auth/invite/generate` needs an authenticated session and refuses without TLS (`handlers.go:392-394`); invite URL is built as `https://<domain>:<remotePort>/login?setup_token=` (`handlers.go:442`). Account page (`web-app/src/app/account/page.tsx`) hosts the "Add New Device" flow. VERIFIED.

## 1. Existing OSS

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| go-webauthn (already in go.mod) for the server ceremony | Already used and tested (`webauthn_test.go`); handles challenge, origin, RP ID hash, signature, counter | RP ID/origin handling is per-instance config; proxy host must be fed in by us | Recommended |
| @simplewebauthn/browser vs in-repo passkey.ts | Already adopted; passkey.ts only adds fetch calls. Replacing gains nothing | None new | Recommended (keep as is; extend passkey.ts) |
| Go session/cookie libs (gorilla/sessions, scs) | Mature cookie handling | New dependency for a single-user token store that already has TTL, revoke and persistence; our needs (fixed TTL, revoke, expiry timestamp) are about 20 lines on `SessionManager`; signed-cookie libs would not give server-side revoke by themselves | Not recommended |
| React auth-status/countdown hook libs (react-countdown, react-use `useInterval`, TanStack Query polling) | Less code to write | Countdown is a `setInterval` plus a server-supplied expiry; adds a dependency and bundle weight for about 30 lines; repo has jscpd/lint overhead and a Next-migration constraint. Check whether TanStack Query/SWR is already in package.json before deciding on status refresh; if present, use it for the low-frequency refresh only | Not recommended (small in-repo hook) |

## 2. SaaS / managed identity

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| Auth0 / Clerk | Full user mgmt, passkeys hosted | Cost and lock-in for one user; adds an external dependency in the auth path of a dev tool; token/session data leaves the machine; out of scope per requirements (no multi-user, no new auth methods); Coder/workspace proxy already authenticates | Not recommended |
| Cloudflare Access | Strong edge auth, JWT assertion | Needs a Cloudflare tunnel/zone the owner does not run in front of this proxy; lock-in; extra hop | Not recommended |
| Tailscale serve identity headers | Zero-code identity from `Tailscale-User-Login` | Only applies if served via Tailscale; the owner's path is the workspace app proxy. Header trust is the same trust model as HostGuard and the proxy rules are explicitly out of scope | Viable only as a future, separate trusted-proxy feature |
| Consume identity headers the trusted proxy already sends | No new credential at all | UNVERIFIED that the workspace proxy forwards any identity header; requirements say not to change proxy-header rules and PR #1826 chose a local login precisely because proxy identity was not used. Open question for the plan: grep PR #1826 for header handling before ruling out | Viable, needs a check; not the baseline |

Data residency: no requirement, but every SaaS option puts session material off-box, which the current design avoids.

## 3. LLM-written bespoke code vs library for security parts

Rule: custom code is acceptable where it composes stdlib primitives the repo already uses correctly; reckless where it reimplements a protocol.

- WebAuthn ceremony (challenge, attestation/assertion verification, RP ID hash, origin match, signature, sign counter): do not hand-write. Use go-webauthn and @simplewebauthn/browser only. Reckless otherwise.
- Constant-time compare: use `crypto/subtle.ConstantTimeCompare`, already the repo's pattern (5 sites). Note it leaks length; tokens are fixed-length random hex so this is fine.
- Token generation: crypto/rand via `randomHex` (VERIFIED exists in `session.go:274`); do not use math/rand.
- Session expiry: server-side TTL map already exists. Adding an expiry timestamp to `/auth/status` and a logout calling `RevokeAuthSession` is composition of existing pieces. Fine to write; test clock with an injected `now`.
- Cookie flags: `Secure` currently depends on `r.TLS != nil` (`localtoken.go:142`); deriving it from `X-Forwarded-Proto` only for trusted-proxy requests is bespoke trust logic, so put it in one small, table-tested function.
- Logout CSRF: POST plus SameSite and an Origin check; copy the `generateInvite` Origin-check pattern rather than inventing one.

## 4. Fork / adapt the passkey invite/registration flow

Verdict: Recommended for Phase 2.

Pros:
- `register/begin` and `register/finish` already accept "authenticated" as the gate (`handlers.go:136`), so a token-authenticated cookie session can register with no setup token. The local-login cookie must be accepted by that gate; confirm in the plan how `h.wa` (nil on the local listener per requirements) is wired.
- `webauthnForHost` already derives the RP ID from the request Host and can register a new RPID on demand through `hostnameValidator`, which is the extension point for a trusted proxy host.
- go-webauthn validates the origin from the browser's clientDataJSON against `RPOrigins` (the library's design; INFERRED, not run here), so a proxied page origin works if `https://<proxy-host>` is in `RPOrigins`, independent of the `http://localhost` the server sees.
- Account page "Add New Device" modal and `passkey.ts` `registerPasskey` are reusable UI/client code.

Cons and risks:
- `generateInvite` refuses without TLS and builds a `:remotePort` URL; it is the wrong shape for the proxy origin. Do not use invites here; use the authenticated-session path instead.
- `webauthnForHost` keys on `r.Host`; behind a proxy the Host is forwarded, and `hostnameValidator` is LAN-name oriented, so it needs a trusted-proxy-host allowance. Must be unit-tested with forwarded hosts and a real proxy origin check (cannot be automated).
- RP ID must be a registrable suffix of the page origin; a workspace-app proxy domain shared across users would make a broad RP ID unwise (choose the full proxy host).
- Passkeys registered on `:8444` LAN names will not work on the proxy origin; they are separate credentials, so store them with the RP ID or accept shared storage.

## Recommendation

Build the Phase 1 UX in-repo on `SessionManager` and `LocalLogin` (no new dependency). For Phase 2, adapt the existing authenticated passkey registration path with go-webauthn and the already-installed @simplewebauthn/browser; add no SaaS or session library. Check PR #1826 for proxy identity headers before dismissing them.
