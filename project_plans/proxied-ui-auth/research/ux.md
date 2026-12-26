# UX research: proxied-ui-auth

Confidence labels: VERIFIED = read in this repo this session. PRIOR-ART = from general knowledge of the named products, not re-fetched (no web calls made); treat as INFERRED.

## 1. Existing visual language (VERIFIED)

- Login: `web-app/src/app/login/page.tsx` renders a centered 400px card (`login.css.ts`): emoji logo, h1, subtitle, hint, full-width primary button, `error` box (red tint), `secondaryButton`, `caDivider`. Tokens come from `vars.color.*` (`background`, `cardBackground`, `borderColor`, `textPrimary/Secondary/Muted`, `primary`, `primaryText`, `error`; theme contract also has `success/successBg/successText`, `warning/warningBg/warningText`).
- Mode logic today: `isSetup = !hasCredentials || !!setupToken` shows "Register Passkey" and "use the setup URL printed in the server console". That is the dead end in token mode. The page redirects home when `!authEnabled || authenticated`.
- `AuthContext.tsx` holds `authEnabled, authenticated, hasCredentials, setupActive, loading`, fetched once on mount via `refresh()`; there is no polling, no method, no expiry. On fetch failure it sets `authEnabled:false` (fails open in the UI, which would hide an expiry as "no auth").
- Header (`Header.tsx`): "Account" is a `navLink` inside `<nav id="mobile-nav">`, shown if `authEnabled && authenticated`. Right-side actions are icon buttons (notifications bell, debug, shortcuts, "+" new session) with `aria-label`s. Header nav collapses below 900px; BottomNav takes over (<=768px sidebar hidden).
- BottomNav (`BottomNav.tsx`): primary tabs plus a "More" sheet (`aria-label="More navigation"`, Escape closes, grouped sections). Account is not a bottom tab; on phones the only place to put sign-in state/sign-out is the More sheet or the Account page.
- Account page (`app/account/page.tsx`): sections with `h2.sectionTitle`, modals with `h2.modalTitle`; it is passkey-list-only, no logout button seen (grep for "Sign out" found none).
- Reusable: `styles/a11y.css.ts` `visuallyHidden` for aria-live announcers; `animations.css.ts`/`globalEffects.css.ts` already wrap motion in `prefers-reduced-motion`; `modalChrome.css.ts` has `:focus-visible`. The login CSS comment notes opacity dimming of `textMuted` fails 4.5:1: do not dim text for disabled/expired states.
- Gap: `login.css.ts` has no `:focus-visible` rule for `button`/`secondaryButton` (only global styles might cover it; UNVERIFIED). Check before relying on it.

## 2. Comparable patterns (PRIOR-ART)

| Product | Flow | What works | Lesson |
|---|---|---|---|
| Jupyter | Server prints `?token=` URL at start; login page also has a token paste field and "Setup a password" | Page itself explains where to find the token, with the exact command (`jupyter server list`) | Put the minting command on the page; offer paste as fallback |
| code-server | Password from config file; login form; "Incorrect password" inline; rate-limit message | Plain single-field form, specific error | Keep error text specific and inline |
| Tailscale serve / Funnel | Identity from tailnet headers, no login page | Zero-click when the proxy vouches | Our trusted-proxy hosts are the analogue; the login page should only appear when the extra gate (`require_local_auth`) is on, and say why |
| Cloudflare Access | Redirect to IdP, then app; "Session expired, sign in again" interstitial; shows session duration in admin | Distinct "expired" screen vs "never signed in"; return-to path preserved | Show a different headline for expired vs first visit; preserve the original path through sign-in |
| GitHub CLI device flow / `gh auth login` | CLI shows one-time code, browser enters it | Short-lived code, copy affordance, explicit countdown semantics | Matches our CLI-minted 60s code; our direction is reversed (CLI mints the link), so the page must show the command, not a code input |
| Google / GitHub account menus | Avatar menu shows identity, method, "Sign out" | Sign-out lives in a menu, not a top-level nav link | Put Sign out inside an identity menu, not next to nav links |

Signed-in indicator conventions: a compact chip or avatar button in the header's right cluster; opens a popover with method, absolute expiry, and Sign out. Time remaining is shown coarse (">1h", "12 min") and becomes prominent only inside the warning window. Expiry warning is a non-modal toast/banner with "Extend/Sign in again", never a blocking modal that steals focus (WCAG 2.2.1 Timing Adjustable: user must be able to extend or be warned at least 20s before; for a CLI-minted session "extend" means re-run the command, so the warning must carry the command).

## 3. Mental models (INFERRED)

- Developer behind a workspace proxy already signed in to the proxy (Coder) once; they expect the app to "just work" and see a second gate as a bug. The login page must therefore say in one line why it appears: "This workspace requires a second sign-in."
- Desktop: has a terminal one tab away; copy-paste of a one-liner is natural. Phone: no terminal handy and typing a command is hostile; the phone path is passkey (Phase 2) or a link minted on desktop and opened on phone. The Phase 1 page should be honest: "Run this on your workspace terminal" and for phone, offer "send link" via the browser share/copy of the minted URL only if the server can support it (design question, not a UX assumption).
- "Signed in" is read as a durable state; 12h fixed TTL surprises people mid-task. Surface the end time as an absolute local clock time ("until 18:42") plus relative; users plan around clock times.
- The one-time link is read as a bearer secret: users expect "open it once, don't share it". Say so, and show that a used/expired code fails closed.

## 4. Jobs to be done

- Functional: get into the UI quickly and repeatably; know whether I am signed in and for how long; sign out on a shared or borrowed machine; recover from expiry without losing my place or an in-flight action.
- Emotional: confidence that the gate is real (not an open door); no anxiety about silent expiry; no feeling of being locked out when the only recovery path is a CLI I forgot.
- Social: look competent when demoing or sharing a screen (no secrets visible, no scary error); be able to hand a link to a teammate's device deliberately, and know it's one-time.

## 5. Recommended page and header design

Login page, token mode (`authEnabled && !hasCredentials && method=token`, new status field needed; do not infer from `has_credentials=false`, which is ambiguous with passkey first-run):
1. Headline "Sign in to Stapler Squad", subtitle "This workspace requires a one-time sign-in link."
2. Numbered steps: (1) "Run this in a terminal on the workspace", code block with the command and a Copy button; (2) "Open the link it prints in this browser"; (3) "Come back here and press Check again" (re-check button; also auto-recheck on window `focus`/`visibilitychange`, which removes the button press in the common case).
3. Copy button: label swaps to "Copied" and an `aria-live="polite"` visuallyHidden region announces "Command copied"; on clipboard failure (insecure context, permission denied) select the text and show "Press Ctrl/Cmd+C to copy". The command stays as selectable text in a `<pre>` or `<code>` with `tabIndex=0`.
4. Never show Register Passkey in this mode until Phase 2 flag is on; then show it only to authenticated token sessions, in the Account page, not on the login page.
5. Variants by state: first visit ("Sign in"), expired ("Your session ended at HH:MM. Sign in again.", driven by a `reason=expired` query param or sessionStorage flag), wrong/expired code (arrives via redirect with `?error=invalid_code`; message "That link expired or was already used. Run the command again; links last 60 seconds and work once."), already signed in in another tab (auto-navigate; BroadcastChannel is optional because the `focus` re-check covers most of it).
6. Preserve and restore the intended path (`?next=` validated as same-origin relative path to avoid open redirect).

Header indicator: a chip button in the right action cluster, e.g. a lock icon plus "12h" / "42m" (text, not color alone), `aria-label="Signed in with sign-in link, expires in 42 minutes. Open account menu"`, `aria-haspopup="menu"`/`aria-expanded`. Popover: method label, "Expires 18:42 (in 42 min)", "Sign out" (POST, then route to login with a "Signed out" notice), "Account". Below 768px the chip is hidden by the same rule as other header actions, so add an entry in the BottomNav "More" sheet: a row "Signed in (link) - 42m" and "Sign out". Hide entirely when `!authEnabled`; in `:8444` passkey mode show method "Passkey" using the same chip so the two modes look consistent.

Expiry UX: compute remaining from a server-provided `expires_in_seconds` captured at fetch time plus a local monotonic clock (`performance.now()`), not `Date.now()` vs server absolute time, to avoid skew; also return the absolute timestamp for display only. Warn at 10 min and again at 2 min with a polite live-region toast and a persistent banner whose action reveals the mint command; on 401 from any API call or on timer end, show the re-sign-in screen non-destructively (keep unsaved form state if any; at minimum do not clear drafts silently). Refresh status at >=30s intervals and on tab focus (matches the NFR).

## 6. Accessibility checklist (WCAG 2.2 AA; Axe CI blocks AA) (INFERRED from the standard unless marked)

- Focus: on login route load, move focus to the h1 or the first actionable element; use `<main id="main-content">` (already present, VERIFIED). After Check again fails, keep focus on the button and announce the result. On copy, keep focus on the button (do not move it).
- Status messages (4.1.3): copy result, "not signed in yet", expiry warnings via `role="status"`/`aria-live="polite"`; use `role="alert"` only for the final "session expired" and for errors. Do not re-announce the countdown every second; announce at thresholds only. A ticking text node inside a live region is an anti-pattern.
- Timing (2.2.1): warn before expiry with a way to act; document that the session is fixed-length.
- Contrast (1.4.3, 1.4.11): 4.5:1 for text, 3:1 for the chip border/icon and focus ring. Use `warningText/warningBg` tokens for the near-expiry state and add text, not color alone (1.4.1). Do not use opacity to dim text (existing comment in `login.css.ts`).
- Focus appearance (2.4.7, 2.4.11 not obscured): visible `:focus-visible` outline on the copy button, chip, and menu items; the sticky header and BottomNav must not cover a focused element (2.4.11), relevant on phones with the More sheet.
- Target size (2.5.8): chip, copy button and menu items at least 24x24 CSS px; phone targets 44px preferred, matching the 0.75rem-padding button.
- Keyboard: popover menu opens with Enter/Space, arrows move, Escape closes and returns focus to the chip (BottomNav More sheet already handles Escape, VERIFIED); command block reachable and selectable by keyboard.
- Reduced motion: any toast slide-in or countdown transition behind `prefers-reduced-motion` (pattern already in `animations.css.ts`).
- Names (4.1.2): icon-only controls need `aria-label`; the emoji logo should be `aria-hidden`.
- Forms: if a paste-code fallback input is added, associate a `<label>`, `autocomplete="one-time-code"`, `inputmode` text, error linked via `aria-describedby`.
- Reflow/zoom (1.4.10): the command block must wrap or scroll horizontally inside the card at 320px width.

## 7. Error and edge states

| State | Cause | Graceful behavior |
|---|---|---|
| Expired code | >60s after mint | Redirect to login with `?error=expired_code`; explain 60s TTL and show command again |
| Wrong/used code | reuse or typo | Same screen; do not reveal which (avoids oracle); generic "expired or already used" |
| Rate-limited | repeated bad attempts | Say "Too many attempts, wait N seconds" if the server returns it |
| Already signed in, other tab | cookie shared | Login page `focus` re-check sees `authenticated` and navigates; header chips in other tabs update on focus |
| Session expired mid-action | 12h elapsed | Intercept 401: show re-sign-in dialog or page with return path, preserve drafts, mark in-flight mutation as failed with a retry after sign-in; the AuthContext catch branch currently flips `authEnabled:false` on any error, which would hide this: separate "unreachable" from "unauthenticated" |
| Server unreachable | proxy/workspace asleep | Distinct "Can't reach server" state, not the sign-in page |
| Logout CSRF / double logout | stale tab | POST only; a second logout is idempotent and lands on login |
| Passkey ceremony cancelled | user dismisses prompt (`NotAllowedError`) | Quiet "Cancelled, try again", no red error box |
| Passkey unsupported / insecure context | `window.PublicKeyCredential` missing, `http:` non-localhost | Hide the passkey action and explain "needs HTTPS and a passkey-capable browser"; fall back to the command flow. Behind a TLS proxy the page is `https:`, but check `window.isSecureContext` |
| Passkey wrong RP/origin | proxy origin mismatch | Surface a specific message ("passkey is registered for another address") rather than the raw DOMException text |
| No clipboard permission | `navigator.clipboard` undefined or rejected | Fall back to select-all plus manual copy hint; never throw |
| Phone user without terminal | | Offer "Open this page on a device with the workspace terminal", and Phase 2 passkey as the graduation path |

## 8. Open questions answered (UX view only)

- Expiry as timestamp vs seconds: send both; drive the countdown from seconds plus a local monotonic clock, show the absolute time from the timestamp in local format.
- Sign out revoke vs clear cookie: users expect revoke on shared machines; UX copy "Sign out" implies revocation, so revoke server-side or label it honestly.
- BroadcastChannel: not required for v1; `visibilitychange`/`focus` re-check gives the same outcome with less code.
- Command source: static text with a placeholder the server cannot fill is a dead end; prefer a server-provided `login_command_hint` in status (or a documented env-configured template) and keep a generic fallback. The workspace name is unknown to the server, so show it with an editable-looking placeholder like `<workspace>` and explain it in a sentence rather than shipping a wrong literal.
