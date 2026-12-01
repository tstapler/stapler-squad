# Sign in to the UI through a trusted proxy

Sign in to a stapler-squad UI that sits behind a reverse proxy, using a one-time link instead of a passkey. This is "token mode": `require_local_auth` is on and the page shows a sign-in command instead of a passkey button.

## Prerequisites

- stapler-squad runs on a workspace with `"require_local_auth": true` in `config.json`.
- The proxy's hostname is listed in `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS` (see [Open the UI through a reverse proxy](dispatch-sessions-over-mcp-and-return-ui-links.md#open-the-ui-through-a-reverse-proxy)).
- A computer with terminal access to the workspace.

## Sign in

1. Open the UI at the proxy URL. Anonymous visitors land on `/login`, which shows the command.
2. Type your workspace name in the "Workspace name" field. The page remembers it for next time.
3. Click "Copy command" and run it in a terminal on your computer. It reads the local API token on the workspace, mints a code and prints a link:

   ```
   https://<proxy-host>/auth/local-login?code=<code>
   ```

4. Open the link in the browser that showed the login page. The server exchanges the code for a session cookie and sends you to the UI. The account chip in the navigation drawer footer (above 768px) and the More sheet's session row show how long the session lasts.

The link works once and expires after 60 seconds. A used, expired or unknown code returns you to `/login` with a notice; run the command again for a new link.

## Session length and expiry

A sign-in session lasts 12 hours. The session row counts down. A banner warns before expiry, and an overlay with the command appears after it. Sign in again with the same steps.

## Sign out

Use "Sign out" in the account chip menu in the navigation drawer footer (above 768px wide) or in the More sheet (the bottom-nav layout, below 900px wide). Sign-out:

- ends the stapler-squad session only. Your workspace sign-in and the proxy's own login are unchanged;
- clears the session cookie on this browser and revokes the session on the server;
- closes this tab's open streams first: the terminal socket pool and the watch transport. Other streams end when the page navigates to `/login`;
- sends other open tabs a hint to refresh. A tab that misses the hint refreshes when it regains focus.

A reload after sign-out stays on `/login`. A failed sign-out leaves the page as is and shows a retry message.

Sign-out never revokes the local API token. Bearer callers (hooks, the MCP proxy) are unaffected.

## What the proxy sees

The code travels in the URL query of the exchange request. The server marks the response `Referrer-Policy: no-referrer` and `Cache-Control: no-store`, and the code is spent by then, but the proxy's access log may keep the burned `?code=` value. A burned code grants nothing. Do not share an unused link.

## Signing in from a phone

A phone cannot run the command itself.

1. Run step 3 above on a computer with terminal access to the workspace.
2. Copy the printed link to the phone through any channel.
3. Open the login page on the phone and paste the link into the "Paste the sign-in link" field, then tap "Open link".

Tapping the link in a messaging app may open an in-app browser with its own cookie jar, so the session lands in the wrong browser. The paste field avoids that.

Phone sign-in with no other device is not supported yet. Passkeys are the planned phone-native path (Phase 2 of the proxied-ui-auth plan).

## `/auth/status` reference

`GET /auth/status` answers anonymous callers; the login page reads it.

| Field | Anonymous | Cookie session | Bearer (local token) |
|---|---|---|---|
| `auth_enabled` | `true` | `true` | `true` |
| `authenticated` | `false` | `true` | `true` |
| `method` | absent | `local_code` | absent |
| `expires_at`, `expires_in_seconds` | absent | present (RFC 3339, whole seconds) | absent |
| `login_methods` | `["local_code"]` | `["local_code"]` | `["local_code"]` |
| `local_token_header_hint` | home-relative path of the token header file | same | same |

`local_token_header_hint` is returned to anonymous callers on purpose: the login page needs it to print the sign-in command. It is a path to the header file, never the token.

`POST /auth/logout` revokes every `cs_auth` session the request presents and clears the cookie. A request that carries an `Origin` header must come from an allowed origin, or it gets `403`.

`passkey_proxy_enabled` does not exist yet. Phase 2 reserves it for passkeys on the proxy origin; today it has no effect.

## Verify through the real proxy

Owner checklist. Run it on a build of the B3 branch head (the PR A and PR B stacks) behind the real proxy. Paste pass or fail for each line into the B3 pull request description; the B stack does not merge without it.

Paste only pass or fail and cookie attributes (`Secure`, `SameSite`, `HttpOnly`, `Path`). Never paste a cookie value, a sign-in link (the code is a credential until used), or HAR or trace files, which contain both.

| # | Check | Expected observation | Result |
|---|---|---|---|
| 1 | `Host` preserved | The proxy host reaches the server unchanged. If the proxy rewrites it, Sign out must still work, because the `Origin` check uses the allowed-origin set. | |
| 2 | Cookie `Secure` behind TLS | In devtools, `Set-Cookie` after the exchange shows `Secure` and `SameSite=Lax`, proving `X-Forwarded-Proto` arrives. | |
| 3 | Sign-in | The page shows the command, the link opens, and the account chip in the drawer footer (above 768px) or the More-sheet session row appears. | |
| 4 | Sign-out | The `POST /auth/logout` with the proxy `Origin` returns 200, the cookie is cleared, and a reload stays signed out. | |
| 5 | Expiry | A pre-expiry banner shows, then the overlay after expiry. Use a short-TTL build, or record a partial check. | |
| 6 | Screen reader | VoiceOver on the desktop browser, and VoiceOver or TalkBack on the phone, read the login page, the chip popover and the two expiry announcements. Fewer than three live-region messages in a 12-minute pass (UX-67). | |
| 7 | Phone and 320px | Sign in on the phone by running step 3 on a computer and pasting the printed link into the page. Check the More-sheet row and Sign out, the layout in a 320px-wide window at 200% text zoom (UX-10, UX-51), and the dark-theme focus ring on the chip (UX-33). | |
| 8 | Degraded criteria | Only if the ADR-005 fallback was taken (the `--test-mode` server ignored `require_local_auth`): walk through UX-08, UX-10, UX-24, UX-51, UX-55 and UX-56. Mark N/A when the Playwright specs ran. | |
