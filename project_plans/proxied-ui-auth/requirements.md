# Requirements: proxied-ui-auth

**Date**: 2026-11-25
**Type**: feature addition
**Complexity**: 3 — system design (two phases, auth boundary, UI plus server, WebAuthn behind a proxy)

## Problem Statement

When the UI on `:8543` is served through a trusted reverse proxy with `require_local_auth` on (PR #1826), the browser experience is wrong and opaque:

1. **The login page offers a flow that cannot work.** In token-login mode `/auth/status` returns `auth_enabled=true, has_credentials=false` (`server/auth/localtoken.go`, `LocalLogin.status`), so `web-app/src/app/login/page.tsx` shows "Set up remote access / Register Passkey" and tells the visitor to use a setup URL from the server console. The local listener has no passkey backend (`h.wa` is nil), so registration fails.
2. **There is almost no feedback that you are signed in.** `Header.tsx` shows only an "Account" link when authenticated. The status payload carries no auth method and no session expiry (sessions last 12h, `localLoginSessionTTL`), and the local-login route set has no logout endpoint (passkey routes have `/auth/logout`).
3. **Signing in is a CLI ritual.** The user must run a one-liner over `work ssh` that mints a 60s single-use code (`POST /auth/local-login/code`, then `GET /auth/local-login?code=...`) every 12 hours, with no in-product hint of the command.

For the owner, who runs stapler-squad on a Dev Workspace and opens it through the workspace app proxy.

## Baseline

Observed live on 2026-11-25 (Dev Workspace, token mode):
- An incognito visitor sees a Register Passkey button that errors; nothing says how to sign in.
- A signed-in user sees no sign-in indicator beyond an "Account" nav link, cannot sign out, and learns the 12h session expired only when calls start returning 401 / the page redirects.
- Re-login needs the CLI one-liner, which exists only in chat history.

## Users / Consumers

- The owner opening the UI through a trusted reverse proxy (browser, desktop and phone).
- Existing passkey users on the `--remote-access` listener (`:8444`), who must not regress.
- Agents/CLI (MCP, hooks) using the Bearer token, who must not be affected.

## Success Metrics

| Behavior | Baseline | Target |
|---|---|---|
| Unauthenticated visitor in token mode reaching a dead end (failing passkey registration) | 1 dead end | 0: every state shows a next action. The page shows how to sign in with a copyable command; on a phone, which cannot run the command, it says to run step 1 on a computer and offers a paste-the-link field. A phone with no other device is not supported in Phase 1 (stated on the page and in the how-to); Phase 2 passkeys are the phone-native path |
| Signed-in state visible without opening a page | none | header chip (above 768px) or More-sheet row (phones) showing method and time remaining, on every page |
| Ability to sign out in token mode | none | one click, returns to the sign-in page, cookie invalidated server-side |
| Session expiry experience | silent 401s | warned at 10 minutes and again at 2 minutes before expiry, and a clear re-sign-in screen after |
| Phase 2: sign-in without the CLI after first token login | CLI one-liner every 12h | passkey registered on the proxy origin in 2 clicks, then one-tap sign-in |

**Post-ship outcome (observed, no target, no alert)**: two weeks after the last merge the owner reads `auth_login_total{method,result}` and `auth_session_expired_total{method}` from the existing OTel pipeline. A login following each expiry shows the re-sign-in path works; a high share of `result="fail"` shows friction in the command or link step. Nothing is built for this beyond the counters already in Observability Requirements.

## Size

Large (3–15M CU): about 10.24M CU in the plan (`implementation/plan.md`, Effort estimate; 71 tasks, 10 epics, 32 stories), price-weighted for all agents incl. review/verify (INFERRED, see ESTIMATION.md). Informational; full scope is the default and this is not a gate.

**Wall-clock blockers**: PR #1826 (trusted proxy hosts) is merged (`gh pr view 1826`: MERGED), so no longer a blocker; WebAuthn-behind-proxy feasibility rests on the owner's real-proxy probe (plan Task 2.1.1b) before Phase 2 is built; browser verification through the proxy needs the owner's signed-in browser (agents cannot pass the proxy's sign-in), and the Phase 1 owner checklist (Task 1.4.3c: real-proxy checks, a screen-reader pass and a phone pass) is a merge gate for the client PR stack; PR CI cycles.

## Constraints

- Public repo: no company hostnames in code, tests or docs (a pre-push guard enforces this).
- Must keep `docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md` accurate and keep its security properties: the listener behind the proxy is unauthenticated unless `require_local_auth` is on; Bearer-token callers unaffected.
- Repo rules in `CLAUDE.md`: e2e conventions (`@feature` header, no `waitForTimeout`, ARIA/`data-testid` locators), `route-meta.ts` rows for new pages, nav facade imports from `@/lib/nav`, feature registry, `make gazelle`, parallel tests, no lasting type aliases.
- Independent adversarial review (two rounds) before merge; PRs ready-for-review by default in this repo.

## Non-functional Requirements

- **Performance SLO**: status checks stay a single cheap request; no extra polling beyond a low-frequency (≥30s) expiry refresh.
- **Scalability**: single-user; not applicable.
- **Security classification**: internal (auth boundary).
- **Data residency**: no special requirements.

## Scope

### In Scope
- Phase 1 (token mode): auth-mode-aware login page with the copyable command to mint a one-time sign-in link and a re-check button; `/auth/status` extended with `method` and session expiry; local-session logout endpoint; header sign-in indicator (method, time remaining, Sign out); pre-expiry and post-expiry UX; docs.
- Phase 2 (proxied passkeys): let an already token-authenticated user register a passkey bound to the trusted proxy origin, and sign in with it later, if WebAuthn RP ID and expected-origin handling can be made correct behind the proxy.
- Tests at every layer, and a verification path through the real proxy origin.

### Out of Scope
- Changing HostGuard or the proxy-header rules (HostGuard is unchanged; `X-Forwarded-Proto` is read only for the cookie `Secure` decision, on trusted hosts); new auth methods (Basic, mTLS, PAKE).
- Multi-user accounts or roles; changes to how Bearer tokens are minted or stored.
- Redesigning the `:8444` remote-access passkey flow beyond sharing UI components.
- Making Coder's own sign-in unnecessary.

## Rabbit Holes

- **WebAuthn RP ID / expected origin behind a proxy**: the page origin is `https://<proxy-host>` but the server sees `http://localhost` with a forwarded Host; go-webauthn config and `passkey_rp_id` are built around LAN names. UNVERIFIED that the current code can do it.
- **Cookie `Secure` flag**: the local-login cookie sets `Secure` only when `r.TLS != nil`, so it is not `Secure` behind a TLS-terminating proxy.
- **Session model**: fixed 12h TTL vs sliding expiry; multi-tab status sync; clock skew between browser and server for "time remaining".
- **Logout CSRF** with `SameSite=Lax` cookies; logout must be POST.
- **Mode detection**: the UI must tell token mode from passkey mode from no-auth using `/auth/status` without breaking the passkey mode's current contract.
- **Build migration**: the build is moving off Next; routing must go through `@/lib/nav` and new pages need `route-meta.ts` rows.

## Alternatives Considered

- Passkeys only: needs the unproven WebAuthn-behind-proxy work before any UX improvement ships; rejected as the first step.
- HTTP Basic auth or token-in-URL: weaker than the existing single-use code exchange (evaluated 2026-11-25).
- No in-product guidance, docs only: leaves the dead-end page and the silent expiry.

## Feasibility Risks

- WebAuthn may not validate a proxied origin without server changes; Phase 2 may need an ADR and could be blocked by library limits.
- The e2e harness (`tests/e2e/global-setup.ts`) runs test-mode servers; covering token mode and trusted-proxy hosts needs a server-pool variant or a unit/integration substitute.
- Verification through the real proxy cannot be automated.

## Observability Requirements

- Log (no secrets) code mint, code exchange success/failure, logout and session expiry at info level with the listener and method; never log codes, cookies or tokens.
- Counters (OTel, bounded labels, injected `authMetrics`): `auth_login_total{method,result}` (`result` is `ok` or `fail`), `auth_logout_total{listener}` (`local`, `remote`, `unknown`), `auth_session_expired_total{method}` (counted where the manager removes an expired entry). One debug line per exchange records the derived cookie `Secure` decision (no secrets). No new alerts.

## Risk Control

- Server changes are additive: new fields on `/auth/status`, new logout route; existing fields and the passkey routes keep their contract.
- **Accepted contract changes** (decided in the ADRs, not additive):
  - A bad, used or expired sign-in code now redirects (302) to `/login?error=invalid_code` instead of returning a plaintext 401 (ADR-006).
  - Credential reads accept any valid `cs_auth` cookie among several (cookie tossing), so the read path of `middleware.Auth` and the `server/auth` readers changes (ADR-002 decision 7).
  - `httpHandlers.logout` clears with a request-derived `Secure` rule unless the request is stamped `remote` (ADR-002 decision 2).
  - Phase 2 with remote access on and the flag on: plain `localhost:8543` no longer accepts a setup token for the first passkey; only `:8444` does (ADR-004).
- **Accepted in-scope hardening drift** (found in review, kept in scope): cookie-tossing handling, `?code=` redaction in span attributes, the hardened `next=` round trip, `Referrer-Policy: no-referrer` on the exchange, and a client socket-close registry for sign-out.
- **Decision**: the session keeps a fixed 12h expiry (no sliding expiry); ADR-003 records why.
- Phase 2 passkey registration behind a flag defaulting off until verified on a real proxy origin.
- Rollback: revert the PR; `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS` and `require_local_auth` can be turned off to restore the previous behavior.

## Open Questions

Five questions were decided during planning (the last five bullets); one remains open (the first bullet). The plan's Unresolved Questions hold the implementation-level ones.

- **OPEN (the single remaining question)**: may the command prefix shown on the login page be `work ssh WORKSPACE_NAME --` in the public repo (it names a CLI, not a host), or should it be a generic `ssh WORKSPACE_NAME`? Default: `work ssh WORKSPACE_NAME --`, user-editable and remembered. Owner: repo owner. Affects only the default string in plan Task 1.3.1a; it does not block any other task.

- Can go-webauthn be configured with RP ID and origins for the proxy host while the request arrives as `http://localhost` with a forwarded Host? DECIDED (ADR-004): yes by design, one instance per trusted proxy host via `RegisterOrigin`, RP ID matched exactly; confirmed only by the unit spike (Task 2.1.1a) plus the owner's real-proxy probe (Task 2.1.1b).
- Absolute timestamp or remaining seconds for expiry? DECIDED (ADR-001 decision 7): both; the client counts down from `expires_in_seconds` on its own monotonic clock and shows `expires_at` only as display.
- Should Sign out revoke the server-side session or just clear the cookie? DECIDED (ADR-002 decision 4): revoke server-side, idempotent, presented `cs_auth` values only.
- Auto-detect a signed-in state in another tab (BroadcastChannel)? DECIDED (ADR-003 decision 7): a guarded refetch hint; the focus refresh stays the reliable path.
- Where does the one-time sign-in command come from? DECIDED (ADR-006): built client-side from allowlisted origin, workspace label and the server's `local_token_header_hint` (ADR-001 decision 8); no unauthenticated mint endpoint.
