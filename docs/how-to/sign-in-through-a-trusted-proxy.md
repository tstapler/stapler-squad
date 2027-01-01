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

## Owner-only actions need a sign-in even without `require_local_auth`

Waiving a criterion, approving or rejecting a plan, turning on skip-planning or auto-approve-plan for a backlog item, and answering an owner-action request need a signed-in browser on every server, including from localhost. The API token is not enough. The UI asks you to sign in the first time, then completes the action. On a server without `require_local_auth`, `GET /auth/status` reports this as `owner_signed_in`.

`stapler-squad --open-url <ssq:// link>` also opens a signed-in browser.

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

Phone sign-in with no other device needs a passkey you added earlier from a computer: see [Enable passkeys on the proxy address](#enable-passkeys-on-the-proxy-address).

## Add a device when `setup_token_bootstrap_only` is on

This is about the remote-access (`:8444`) address, not the proxy. With the flag on, `stapler-squad print-qr-codes` refuses while a passkey is registered for that address. Passkeys registered on a proxy address do not count.

- To add a device, create an invite from a browser that is signed in.
- If no passkey works, for example after the host name changed (a passkey is bound to the name it was registered under, and the server does not record that name), remove `passkeys.json` from the config directory, restart the server, then run `print-qr-codes`. This removes every passkey, including proxy ones.
- Restart before running `print-qr-codes`: the running server keeps passkeys in memory until then.

## Enable passkeys on the proxy address

Passkeys are off by default. With the `passkey_proxy_enabled` feature flag on, you can add a passkey for the proxy address while signed in with the command, then sign in later with one tap. The sign-in command stays on the login page as the fallback.

### Prerequisites

1. The proxy preserves the `Host` header, so the server sees the proxy hostname unchanged.
2. The proxy hostname is listed in `STAPLER_SQUAD_TRUSTED_PROXY_HOSTS`. Only those hosts can get a passkey, and each one matches exactly (a subdomain does not inherit it).
3. You open the UI over HTTPS. Browsers refuse WebAuthn on an insecure origin, and the page then says "Passkeys need HTTPS and a passkey-capable browser".

### Turn it on for one workspace

Set the flag in that workspace's `~/.stapler-squad/config.json`, then restart stapler-squad. The flag is read at startup.

```json
{
  "require_local_auth": true,
  "feature_flags": { "passkey_proxy_enabled": true }
}
```

- It works without `--remote-access`: the server builds a token-only passkey stack, stores credentials in `passkeys.json` under the config directory, and mounts the passkey routes once.
- With `--remote-access` on, it reuses the existing passkey handler and adds your trusted hosts as allowed origins.
- With remote access on and the flag on, plain `localhost:8543` no longer accepts a setup token for the first passkey. Adding a passkey needs a signed-in session. The setup-token bootstrap still works on the `:8444` listener, as before. While no passkey exists for the `:8444` address, remote access prints a one-hour setup token and QR code at every start, even when passkeys registered on a proxy address exist.

### Add and use a passkey

1. Sign in with the command. Open **Account**.
2. Choose "Add a passkey for `<proxy-host>`" and confirm. The dialog states that the passkey works only at that address, lasts as long as you keep it, and can be removed from the page.
3. Approve the browser prompt. The list shows the passkey with its address. The list holds only passkeys for the address you are on, so passkeys added at other addresses, and passkeys from before this feature, do not appear here. The add button only appears when you are signed in at a trusted proxy address; on `localhost` or a LAN address it is hidden.
4. Next time, choose "Sign in with passkey" on the login page. A passkey session lasts 12 hours, the same as a command session, and the chip reads "Passkey".

Your device asks for a fingerprint, face or PIN when you add and when you use a passkey. A session on a proxy address lists and removes only the passkeys registered on that address.

If the browser prompt is cancelled the dialog says "Cancelled, try again". If the passkey does not work at sign-in (for example it was registered at another address), the page says "Passkey did not work. Use the command below, then add a passkey for this address in Account." and the steps stay on screen.

### Owner checklist

Run these through the real proxy and record pass or fail for each. Never paste a cookie value or a sign-in link.

| # | Check | Expected | Result |
|---|---|---|---|
| 1 | Register | **Account** > "Add a passkey for `<proxy-host>`" succeeds and the list shows `<proxy-host>`. | |
| 2 | Sign out | Sign out from the account chip; a reload stays on `/login`. | |
| 3 | Passkey sign-in | "Sign in with passkey" signs you in and the chip shows "Passkey". | |
| 4 | Revoke | Remove one of two passkeys from **Account**; your session stays signed in. Then remove the last one for that address: the server ends the sessions of that address only (sessions on `localhost`, the LAN and other proxy addresses stay signed in), the page returns to `/login`, and the command still signs you in. The login page shows only the command: for that address `/auth/status` reports `has_credentials: false`, so the passkey button is hidden even though `login_methods` still lists `passkey`. | |
| 5 | Safari and iOS | Try "Sign in with passkey" in Safari on iOS. The browser may refuse the prompt if the tap lapses while the page fetches the sign-in challenge; note the outcome. | |

### Roll back

Set `passkey_proxy_enabled` to false and restart. The proxy address stops accepting passkeys, `login_methods` goes back to `["local_code"]`, and the command keeps working. Stored passkeys stay in `passkeys.json` and work again if you turn the flag back on.

If you also roll back to a binary from before this feature, be aware that it does not know the `rp_id` field. Any write it makes to `passkeys.json` (a new passkey, or a sign-in updating the last-used time) drops `rp_id` from every stored passkey. Proxy passkeys then look like LAN passkeys until you register them again on the proxy address. Rolling back to a binary that ignores `rp_id` likewise turns proxy-stamped sessions into LAN-class sessions.

## `/auth/status` reference

`GET /auth/status` answers anonymous callers; the login page reads it.

| Field | Anonymous | Cookie session | Bearer (local token) |
|---|---|---|---|
| `auth_enabled` | `true` | `true` | `true` |
| `authenticated` | `false` | `true` | `true` |
| `method` | absent | `local_code` or `passkey` | absent |
| `expires_at`, `expires_in_seconds` | absent | present (RFC 3339, whole seconds) | absent |
| `login_methods` | `["local_code"]`, or `["local_code","passkey"]` with `passkey_proxy_enabled` on | same as anonymous | same as anonymous |
| `local_token_header_hint` | home-relative path of the token header file | same | same |
| `has_credentials` | with `passkey_proxy_enabled` on, a proxy host: whether a passkey exists for that exact host, and any other address (including `:8444`): whether a LAN passkey exists; otherwise whether any passkey exists | same | same |
| `passkey_rp_id` | absent | the proxy host, only on a trusted proxy address with `passkey_proxy_enabled` on | absent |

`local_token_header_hint` is returned to anonymous callers on purpose: the login page needs it to print the sign-in command. It is a path to the header file, never the token.

`POST /auth/logout` revokes every `cs_auth` session the request presents and clears the cookie. A request that carries an `Origin` header must come from an allowed origin, or it gets `403`.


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
