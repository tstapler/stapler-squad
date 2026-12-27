# UX design: proxied-ui-auth

**Inputs**: `requirements.md`, `research/ux.md`, `implementation/plan.md` (Epics 1.3, 2.3), ADR-001, ADR-003.
**Grounding (VERIFIED by reading source)**: `web-app/src/app/login/page.tsx` + `login.css.ts` (centered 400px card, `vars.color.*` tokens, `button`/`secondaryButton`/`error`/`hint` styles, no `:focus-visible` rules, "no opacity dimming of text" comment); `Header.tsx` (right `actions` cluster of icon buttons with `aria-label`; "Account" is a nav link); `Header.css.ts` (nav hides below 900px; many actions hide at `max-width: 768px` or `1099px`; no `:focus-visible` rules found); `BottomNav.tsx` (More sheet = `role="navigation"` `aria-label="More navigation"`, Escape closes, `moreSheetItem` rows, utility section holds Notifications / handedness / Account; `--bottom-nav-height` published); `theme.css.ts` (tokens `warning/warningBg/warningText`, `success/successBg/successText`).
**Confidence**: wireframes are design intent (not rendered). Where a behavior goes beyond the plan, it is tagged **(ADDITION)** and every ADDITION now has a decision: in (owned by a task) or out (one line). Token contrast numbers below are VERIFIED: computed from the `lightTheme` and `darkTheme` literals in `web-app/src/styles/theme.css.ts` with the same luminance formula as `styles/__tests__/overlayContrastTokens.test.ts` (error tint composited at 10% over `cardBackground`).

**Verified token contrast (WCAG 2.2, against `cardBackground` #f9f9f9 light / #1a1a1a dark)**:

| Pair | Light | Dark | Rule |
|---|---|---|---|
| `error` text on the red tint | 3.18 FAIL | 4.13 FAIL | new notices use `errorText` (7.01 / 8.18, pass); the existing `error` style stays for passkey mode |
| `textMuted` on card | 5.06 | 5.04 | pass |
| `warningText` on `warningBg` | 6.37 | 5.43 | pass |
| `borderColor` on card (non-text 3:1) | 1.25 FAIL | 1.38 FAIL | not used for the command block, input or chip |
| `borderStrong` on card | 2.41 FAIL | 3.60 | not usable in light |
| `textMuted` as a border on card | 5.06 | 5.04 | **use this** for the `<pre>`, input and chip borders |

## 0. Principles

1. Never a dead end: every state has a visible next action.
2. The proxy's sign-in and Stapler Squad's sign-in are different gates; copy always names which one failed.
3. Nothing the user typed is destroyed by an auth event.
4. Time is shown coarse and absolute; the screen reader hears thresholds, not ticks.
5. Reuse the existing card/button/token language; no new visual vocabulary except one warning-tinted strip and a chip.

## 1. Surface inventory

| # | Surface | Type | Phase |
|---|---|---|---|
| S1 | Login page, token mode (three-step flow) | interactive | 1 |
| S2 | Login page state variants: signed out, expired, invalid/used code, server unreachable, proxy HTML | interactive | 1 |
| S3 | Login page, passkey mode unchanged; Phase 2 dual-method layout | interactive | 1 (unchanged) / 2 |
| S4 | Loading skeleton, no-auth redirect, already-signed-in redirect | interactive/transient | 1 |
| S5 | Header chip and account popover (disclosure) | interactive | 1 |
| S6 | BottomNav More-sheet signed-in row (phones) | interactive | 1 |
| S7 | Expiry warning banner and polite live region (10 and 2 min) | interactive | 1 |
| S8 | In-place session-expired overlay with copyable command and draft preservation | interactive | 1 |
| S9 | Sign-out and its confirmation | interactive | 1 |
| S10 | "Register a passkey for this browser" prompt (Account page dialog) | interactive | 2, flag off |
| S11 | Sign-in command text (CLI-facing string) | non-interactive, condensed | 1 |
| S12 | Account page per-origin passkey list | mostly non-interactive, condensed | 2, flag off |

Total: 12 surfaces (10 interactive with full treatment, 2 condensed).

Shared state vocabulary (from ADR-001/003): `loadState` = loading / error / ready; `method` = `local_code` ("Sign-in link"), `passkey` ("Passkey"), `token` ("API token", no expiry), `unknown` (legacy rows); `login_methods` = `["local_code"]`, `["passkey"]`, or both; absent = legacy passkey behavior.

Method display labels (one table, used by chip, menu, More sheet, overlay):

| `method` | Long label (chip name, menu, overlay) | Short label (More-sheet row) |
|---|---|---|
| `local_code` | Sign-in link | link |
| `passkey` | Passkey | passkey |
| `token` | API token | API token |
| `unknown` | Signed in | (omitted: "Signed in") |

---

## S1. Login page, token mode

Shown when `loadState=ready`, `authEnabled`, not `authenticated`, `login_methods` = `["local_code"]`. Reuses `container`/`card` (max 400px; widened to 480px for this mode so the command wraps in fewer lines; still 100% at 320px).

```
+--------------------------------------------------+
|                      (sword, aria-hidden)         |
|            Sign in to Stapler Squad               |   <h1 tabindex=-1, focused on load
|   This workspace requires a one-time sign-in link.|
|                                                    |
|  1  Run this in a terminal on the workspace        |
|     +--------------------------------------+      |
|     | <pre tabindex=0 data-testid=signin-command>  |
|     | work ssh WORKSPACE_NAME -- ...mint command...     |
|     +--------------------------------------+      |
|     Workspace name: [ WORKSPACE_NAME        ]  (edit) |
|     [ Copy command ]                               |
|     (status: "Command copied")  <- role=status     |
|                                                    |
|  2  Open the link it prints in this browser        |
|     The link works once and lasts 60 seconds.      |
|     Don't share it.                                |
|     Link on another device? Paste it here:         |
|     [ Paste the sign-in link        ] [ Open link ]|
|                                                    |
|  3  Come back here                                 |
|     [ Check again ]   Checks automatically when    |
|                       you return to this tab.      |
|  (status: "Not signed in yet") <- role=status      |
|                                                    |
|  On a phone? You can't run step 1 here. Run it on  |
|  a computer, send yourself the printed link, and   |
|  paste it into the field in step 2.                |
+--------------------------------------------------+
```

Design decisions:
- Numbered steps as an `<ol>` with visible numerals; each step is a `<li>` with a heading-like lead sentence (not a heading, to keep one h1).
- Command shown as selectable text in `<pre tabIndex=0>` with `white-space: pre-wrap; overflow-wrap: anywhere` so it reflows at 320px (WCAG 1.4.10). The `WORKSPACE_NAME` placeholder is a `<mark data-testid="workspace-placeholder">`. A labeled text input "Workspace name" beneath it edits the placeholder in place (plan: stored in `localStorage` as `WorkspaceLabel`); after entry the mark disappears and the typed value shows. Command never contains a secret (plan Story 1.3.1).
- No "Register Passkey" button and no "use the setup URL printed in the server console" hint in this mode. The CA-certificate divider stays only when `https:` AND passkey mode (it is irrelevant behind a TLS proxy; hide in token mode).
- Phone path (UX-70): a phone cannot run step 1, so the page says so and offers one aid. The step-2 field "Paste the sign-in link" accepts the link the command printed (copied from the computer and sent to the phone by any channel); "Open link" validates it with `parseSignInLink` (same origin, path `/auth/local-login`, one URL-safe `code`) and navigates to the rebuilt `/auth/local-login?code=<code>` through `assignLocation`, never to the pasted string. This also covers a link tapped inside a messaging app: that app's in-app browser has its own cookie jar, so the cookie would not reach the real browser; pasting into the real browser fixes that. A QR code is not possible because the link is minted on the workspace by the command, not by the page. A phone with no other device cannot sign in during Phase 1; the page and the how-to state it, and Phase 2 passkeys are the phone-native path. The phone line is always present under 600px and a small hint above that.
- Primary action hierarchy: "Copy command" is the primary button (existing `button` style); "Check again" is the `secondaryButton` style (it is the confirm step, but the page also auto-checks).

Interaction flow:

| Step | User | System |
|---|---|---|
| 1 | Opens `/login` (via redirect with `next=`) | Skeleton (S4) then this view; focus moves to h1; if `reason`/`error` present the matching notice renders directly under h1 (S2) |
| 2 | Presses Copy command | `navigator.clipboard.writeText`; label "Copied" for 2s; `role=status` region says "Command copied"; focus stays on button |
| 2a | Clipboard unavailable or rejected | Command text is selected via `Selection` API; status says "Press Ctrl/Cmd+C to copy" (use "Cmd" on macOS, "Ctrl" elsewhere only if reliably detectable, else the plan's "Ctrl/Cmd+C") |
| 2b | (phone, or link on another device) Pastes the printed link and presses Open link | `parseSignInLink` accepts: `assignLocation("/auth/local-login?code=<code>")`; rejects: inline neutral hint "That doesn't look like a sign-in link from this page. Copy the whole link the command printed.", no navigation, pasted text never stored or logged |
| 3 | Runs command in terminal, opens printed link | Server exchanges code, sets cookie, 302 to `/` (ADR-006: `next` is never in the command); the login tab is unaffected and navigates to its own validated `next` on the focus re-check in step 4 |
| 4 | Returns to this tab | `focus`/`visibilitychange` triggers one status fetch; if `authenticated`, `router.replace(validated next)`; if not, silent (no announcement on auto-check unless state changed) |
| 4a | Presses Check again | Button shows "Checking...", `aria-busy=true`, disabled for the request only; result: authenticated leads to redirect; not yet announces "Not signed in yet. Run the command, then open the link." via `role=status`; error goes to S2 unreachable panel |

Exit paths: link opened in another browser/profile or an in-app browser (cookie not shared) is covered by the step 2 text "in this browser" and the paste field; if the user cannot run the command, the phone line, the paste field and, in Phase 2, the passkey button are the alternatives; the page always offers Retry on failure.

Edge cases: placeholder left unedited when copied: the command still contains the bare word `WORKSPACE_NAME`, which fails safely in the terminal (unknown workspace, no redirect or expansion), and the page also shows a one-line inline hint under the input "Replace WORKSPACE_NAME with your workspace name before running" while the placeholder is unedited (not an error, no red, no `role=alert`; plan Story 1.3.1 AC). `next` is never part of the command (ADR-006): it stays in the browser URL, and this tab navigates to the validated `next` when its focus re-check sees `authenticated`. A printed link opened in a different tab lands on `/`. The workspace input accepts only `^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$` (1 to 63 characters, first character a letter or digit); other input is refused with the inline hint "Use letters, digits, dot, dash or underscore, starting with a letter or digit" (not red), and a page origin that fails the origin allowlist shows "Open this page from its normal address to get a sign-in command" instead of a command.

Screen reader: h1 focused on load announces "Sign in to Stapler Squad"; steps read as an ordered list "list, 3 items"; copy button name "Copy command"; the status regions are two persistent, visually-hidden-until-populated `role=status` elements (one for copy, one for check) so text changes announce reliably.

WCAG 2.2 AA: 1.4.3 text on `cardBackground` uses `textPrimary/textSecondary/textMuted` (`textMuted` verified 5.06 light / 5.04 dark, table above); 1.4.11 the command block, paste field and name input borders use `textMuted` (verified 3:1 or better; `borderColor` 1.25/1.38 and `borderStrong` 2.41 in light fail); 2.4.7 add `:focus-visible` 2px outline (offset 2px) to `button`, `secondaryButton`, `<pre>`, input in `login.css.ts` (currently absent); 2.5.8 all targets at least 44px tall on phones, never under 24px; 3.3.2 input has a visible `<label>`; 1.4.1 step state is never color-only; disabled style must not use opacity on text (existing comment): disabled "Checking..." uses `aria-disabled` plus text change and keeps full-contrast text.

---

## S2. Login page state variants

All variants share the S1 layout; they add a notice block directly under the h1 and change the h1 where noted. Notice styles reuse `styles.error` (red tint) for failures and a neutral/`success*` tint for confirmations. A notice always has an icon and text.

| Variant | Trigger | h1 | Notice (exact copy) | Role | Next action |
|---|---|---|---|---|---|
| First visit | no params | Sign in to Stapler Squad | none | n/a | S1 steps |
| Signed out | `?reason=signed_out` | Sign in to Stapler Squad | "You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged." | `status` | S1 steps (command shown) |
| Expired | `?reason=expired` (optionally sessionStorage "ended at HH:MM") | Your session ended. Sign in again. | "Stapler Squad sessions last 12 hours." plus "Your session ended at 18:42." when the time is known | `status` | S1 steps |
| Invalid, expired or used code | `?error=invalid_code` (alias `expired_code`) | Sign in to Stapler Squad | "That link expired or was already used. Links last 60 seconds and work once. Run the command again to get a new one." Same text for unknown code (no oracle). | `alert` | S1 steps; focus stays on the h1 so the alert is read first, and Tab reaches Copy in one stop |
| Rate limited | not emitted | - | **Dropped (decision 2026-11-25).** The exchange handler has no rate limiter (`git grep -n 'rate\|Limiter\|429' origin/main -- server/auth/localtoken.go` matches only the word "deliberately" in a comment); a throttled or failed exchange shows the invalid-code row. `?error=rate_limited` is not a supported value; if it arrives it renders the invalid-code copy. | `alert` | S1 steps |
| Server unreachable | `loadState=error` (fetch failed or non-JSON) | Can't reach the server | "Stapler Squad isn't responding. The workspace may be asleep or the connection dropped." | `alert` | **Retry** button (primary); auto-retry on `focus`/`online`; no redirect, no sign-in steps (we do not know the mode) |
| Proxy sign-in HTML | status returned HTML (content-type not JSON) | Your workspace sign-in may have expired | "The workspace proxy sent a sign-in page instead of Stapler Squad. Reload this page to sign in to the workspace again." | `alert` | **Reload page** button (primary, full reload) and Retry (secondary) |

Wireframe, unreachable:

```
+------------------------------------------+
|        Can't reach the server             |
| (!) Stapler Squad isn't responding. The   |
|     workspace may be asleep or the        |
|     connection dropped.                    |
|     [ Retry ]                              |
|     Checking again when you return to      |
|     this tab.                              |
+------------------------------------------+
```

Behavior: Retry shows "Retrying..." with `aria-busy`; success replaces the panel with S1/S3; failure re-announces "Still can't reach the server" (the alert text changes so it re-announces). The page never navigates away on `error` (ADR-003 #1).

`next` handling: all variants preserve `next` (validated by `safeNextPath`; invalid or looping targets become `/`).

Exit paths: every variant has a labeled button or the S1 steps; unreachable and proxy-HTML have Retry/Reload; none requires knowing a URL.

Accessibility: alerts render on mount inside `<main>` after the h1; error text is not color-only (icon plus words); `role=alert` is used for failures only, `role=status` for signed-out/expired confirmations; contrast of the red text on the red tint was measured: the existing `error` style (`vars.color.error`) is 3.18:1 light and 4.13:1 dark, below 4.5:1, so the new notices use a new style on `vars.color.errorText` (7.01 / 8.18) and the existing `error` style is left untouched (passkey mode stays byte-for-byte). The guard is `authContrastTokens.test.ts` (UX-74).

---

## S3. Login page, passkey mode unchanged; Phase 2 dual layout

**Passkey-only (`login_methods=["passkey"]` or absent with legacy booleans)**: byte-for-byte the current UI: setup branch when `!hasCredentials || setup_token`, sign-in branch otherwise, CA divider on `https:`. Only additions allowed: the `:focus-visible` styles from S1 and `loadState=error` handling from S2 (the unreachable panel replaces the silent redirect).

**Phase 2, `login_methods=["local_code","passkey"]` (flag on)**:

```
+--------------------------------------------+
|            Sign in to Stapler Squad         |
|   [ Sign in with passkey ]   <- primary      |
|   (note after a failure, role=status:        |
|    "Passkey did not work. Use the command    |
|     instead.")                               |
|   ------------- or -------------             |
|   Use a sign-in link  (same 3 steps as S1)   |
+--------------------------------------------+
```

- Passkey button appears only when `window.isSecureContext` and `PublicKeyCredential` exist; otherwise a hint "Passkeys need HTTPS and a passkey-capable browser" replaces it and the steps remain.
- `NotAllowedError` (user cancelled): quiet note "Cancelled. Try again or use the command", no red box. `SecurityError`: "This address cannot use passkeys (the browser rejected the site name)". Server 400 origin mismatch: "This origin is not enabled for passkeys". Wrong RP: never show raw `DOMException` text.
- Registration is never offered on the login page in token mode (it is in Account, S10).
- Focus after cancel returns to the passkey button.

Exit path: the code path is always present; passkey is never the only way in.

---

## S4. Loading, no-auth redirect, already-signed-in redirect

| State | Behavior |
|---|---|
| `loadState=loading` | Card with neutral skeleton (existing "Checking auth status..." text, `role=status`, no spinner-only content); max visible duration is the status fetch; if it exceeds 8 seconds the text becomes "Still checking. The server is slow to respond." (no navigation) |
| `loadState=ready`, `!authEnabled` | `router.replace("/")` (no page flash beyond the skeleton); nothing announced |
| `loadState=ready`, `authenticated` | `router.replace(validated next or "/")`; the header chip shows on the destination |
| `loadState=error` | S2 unreachable panel; never treated as "auth off" |
| Authenticated in another tab | Focus/visibility re-check navigates (BroadcastChannel is only a hint that triggers the same refetch) |

Header, BottomNav and the chip render nothing while `loadState!=ready` except a width-reserved placeholder in the chip slot (prevents layout shift, 1 line high, `aria-hidden`).

Exit path: error state offers Retry; the redirect cannot loop (module-level one-redirect guard, cleared when status returns `authenticated:true`, ADR-003 #3).

---

## S5. Header chip and account popover

Placement: in the right `actions` cluster, after `ConnectionIndicator` and before the "New Session" button, so identity sits with connection status, not with navigation. Visible above 768px; at 768px and below the BottomNav More sheet (S6) takes over, matching the existing `max-width: 768px` hide pattern. Hidden entirely when `!authEnabled` or `loadState!=ready`. The bare "Account" nav link is removed from the wide-screen nav (the popover owns it); the Account page stays routable; the narrow header (hamburger `#mobile-nav`) keeps an Account link. **(ADDITION, decided in, owned by Task 1.3.2b)**: at 769-899px the chip shows, so the nav Account link is removed only at 900px and above; implementation must not leave a width with neither entry point.

Chip (closed):

```
 [ lock-icon  11h ]     normal       (border 3:1, textSecondary)
 [ lock-icon  42m ]     normal
 [ clock-icon  9m  Expires soon ]  warning tokens; the label is always shown with the chip (the chip only renders above 768px)
 [ lock-icon  Signed in ]  more than 48h left, or method=token (no expiry)
```

Time format rules (coarse): more than 48h: "Signed in"; 60 minutes to 48h: whole hours rounded down ("11h"); 1 to 59 minutes: "42m"; under 1 minute: "<1m"; expired: chip becomes "Signed out" with warning-red icon until S8 handles it. The visible text updates once per minute; it is **not** in a live region.

Accessible name: "Signed in with sign-in link, expires in 42 minutes. Open account menu"; for `token` or more than 48h: "Signed in with API token. Open account menu" / "Signed in with sign-in link. Open account menu". `aria-expanded` and `aria-controls="auth-menu"`; no `aria-haspopup` and no `role=menu` (a disclosure popover, below). The name is recomputed with the visible text (once per minute). That is not a contradiction with "no ticking announcements": the chip is a button outside any live region, so assistive technology reads the name only when the chip takes focus, never on a tick (UX-30).

Popover (open), a disclosure and not an ARIA menu (two items do not justify the menu pattern's arrow-key and focus contract, which is fragile on touch and with screen readers):

```
 [ lock 42m ]
   +-------------------------------------+
   | Signed in                            |  heading text
   | Method: Sign-in link                 |  static text
   | Expires 18:42 (in 42 min)            |  static text
   | (offline only) Couldn't refresh.     |
   |   Showing the last known time.       |
   |--------------------------------------|
   | Account                              |  link
   | Sign out                             |  button
   +-------------------------------------+
```

- Structure: the panel is `<div id="auth-menu" role="group" aria-label="Session">` holding the static text lines and a `<ul>` with the Account link and the Sign out button. No `aria-describedby` tricks: the lines are ordinary content reached in reading order.
- Open and close: Enter or Space on the chip toggles it (native button); focus stays on the chip, and Tab moves into the panel in DOM order (Account, then Sign out); Escape closes and returns focus to the chip; focus leaving the panel or a click outside closes it. No arrow-key handling.
- Absolute expiry uses the user's locale (`Intl.DateTimeFormat`, hour+minute); if it crosses midnight show the weekday ("Expires Thu 02:15").
- `token` method shows "Method: API token" and "No expiry" and omits Sign out? Sign out still shown; it clears the cookie only: label stays "Sign out". For `unknown` (legacy row): "Method: Signed in", expiry line shown if present.
- Warning state: when remaining is at most 10 minutes the popover gains a first row "Session ends soon. Show sign-in command" (button) that opens the same command panel as S7 (reuse, not a second copy).
- Touch target at least 32x32 on desktop widths, chip height 32px.

Offline (UX-73): if a periodic status refresh fails, the chip keeps the last known time, never clears the signed-in state (ADR-003 #1) and shows a small dot. A `title` alone is not enough (not reachable by touch, keyboard or screen reader), so: (1) chip accessible name gets visually hidden text appended, ", connection check failed, showing last known time"; (2) the popover shows the non-live line "Couldn't refresh. Showing the last known time."; (3) the More-sheet row's second line reads "Couldn't refresh, last known time" in place of the expiry line's position; (4) the banner is driven by the monotonic clock, so it behaves as when online and its copy action works offline; (5) the overlay opens only on a confirming 401 or a confirming refetch returning unauthenticated, never on a failed refresh. A later successful refresh removes all of it. None of this text is in a live region.

WCAG: 4.1.2 name/role/value; 2.1.1 full keyboard; 2.4.7 focus-visible ring (3:1) on chip and popover items (add to `AuthIndicator.css.ts`; `Header.css.ts` has none to inherit); 1.4.11 the chip border uses `textMuted` (table above); 1.4.1 warning is icon + text + warning tokens; 2.5.8 sizes; 1.4.13 the popover is click-triggered not hover, so no hover-content rule issue; reduced motion: no popover animation under `prefers-reduced-motion`.

---

## S6. BottomNav More-sheet signed-in row (phones, 768px and below)

In `moreSheetUtilitySection`, above the Account item (replacing the standalone Account row's position as the identity block):

```
+------------------------------------------+
| More                                      |
| ... existing grouped links ...            |
| ---- utility ----                          |
| (bell)  Notifications (3)                  |
| (hand)  Switch to left-handed              |
| (lock)  Signed in (link) - 42m             |  non-interactive row, aria-label
|         Expires 18:42                      |  (offline: "Couldn't refresh, last known time")
| (user)  Account                            |
| (out)   Sign out                           |  button, min-height 44px
+------------------------------------------+
```

- Row text uses the short label from the method table: "Signed in (link) - 42m", "Signed in (passkey) - 9h", "Signed in (API token)". Second line "Expires 18:42" (omitted for `token`). Warning state (at most 10 min): row uses `warningBg/warningText`, icon changes, text "Expires soon - 9m".
- The info row is `role="group" aria-label="Session"` with the text as content (static, read when the sheet opens; not live).
- "Sign out" is a `moreSheetItem` button, min-height 44px (the sheet items already use full-width rows; verify height), `data-testid="more-signout"`. Pressing it runs the same `logout` flow as S5/S9 and closes the sheet.
- Escape and backdrop click close the sheet (existing). **(ADDITION, decided out)**: no warning dot on the More tab; the banner (S7) already covers phone warnings and a dot would be a second signal for the same event.
- Hidden when `!authEnabled || !authenticated`.
- Sheet and keyboard: focus a focused item must not be hidden behind the BottomNav (2.4.11): the sheet already sits above the nav; verify with `--bottom-nav-height` padding on the scroll container.

Exit path: Escape/backdrop; Sign out failure shows inline `role=alert` row text "Couldn't sign out. Try again." under the button and keeps the sheet open (see S9).

---

## S7. Expiry warning banner and live region

Two thresholds: 10 minutes (`soon`) and 2 minutes (`imminent`), computed from the monotonic clock (ADR-001 #7, ADR-003 #6). The banner is non-modal, never steals focus.

```
+---------------------------------------------------------------+
| (clock) Session ends in 10 minutes (at 18:42).                 |
|         [ Show sign-in command ]   [ Dismiss ]                 |
+---------------------------------------------------------------+
  expanded after "Show sign-in command":
|   Run this on the workspace to start a new session:            |
|   <pre tabindex=0 data-testid=expiry-command>...</pre>         |
|   [ Copy command ]                                              |
|   Your current session keeps working until 18:42.               |
```

- Placement: a strip directly below the sticky header (full width, inside the page flow, `position: sticky` under the header so it is not scrolled away); on phones it sits below the header and above content (never behind the BottomNav). Must not cover focused elements (2.4.11): content gets matching scroll-padding.
- Style: `warningBg` / `warningText`, 1px border, icon + text; at 2 minutes the strip title weight increases and the text reads "Session ends in 2 minutes (at 18:42)" (not color-only; icon changes from clock to alert-triangle).
- Live region: a **separate** persistent visually-hidden `role="status"` element (`aria-live="polite"`, `aria-atomic="true"`) holds the announcement. Its text changes exactly twice per session: "Session ends in 10 minutes" and "Session ends in 2 minutes". The visible countdown text is not inside it, and nothing announces per minute.
- Dismiss: hides the banner for that threshold only; the 2-minute banner re-appears even if the 10-minute one was dismissed; the chip stays in warning style. Dismiss returns focus to the previously focused element (it was never moved); if the dismiss button had focus, focus goes to the chip.
- Show sign-in command expands in place (disclosure, `aria-expanded`); copy behavior is identical to S1 (shared piece `SignInSteps`'s command block).
- If the user re-authenticates in time (status refresh shows a later `expires_at`), the banner disappears and the live region says "Session extended until HH:MM" once.
- Sessions with `method=token` or more than 48h left never show the banner.
- Clock events: after a tab suspend, on `visibilitychange` the status is re-fetched before the banner decides (avoid false "ends in 2 minutes" after a sleep); if the refetch shows expired go to S8.

Exit path: Dismiss, or act via command; the banner never blocks content. At 0 the overlay (S8) takes over only after a confirming refetch/401.

WCAG: 2.2.1 Timing Adjustable (warning at least 20 seconds before, a way to extend by re-running the command, documented fixed TTL); 4.1.3 status messages; 1.4.3/1.4.11 with warning tokens; 2.3.3 / reduced motion: no slide-in under `prefers-reduced-motion`; 1.4.10 reflow: buttons wrap under the text at 320px.

---

## S8. In-place session-expired overlay

Triggers: a 401 from any interactive page call, or the clock reaching 0 with a confirming refetch returning unauthenticated. Non-interactive pages (login, no shell) still use the redirect with `next`.

```
 (page behind: inert, still visible, drafts intact)
+----------------------------------------------------+
| role=alertdialog aria-modal=true                    |
|  Your session ended at 18:42           <h2 tabindex=-1, receives focus
|  Your work on this page is still here. Sign in      |
|  again and the page will reload.                    |
|  1  Run this on the workspace                       |
|     <pre tabindex=0 data-testid=overlay-command>    |
|     ...command...                                   |
|     [ Copy command ]                                |
|  2  Open the link it prints in this browser         |
|  3  [ Check again ]                                 |
|  [ Go to sign-in page ]   [ Keep looking at the page ]|
|  (Escape = Keep looking at the page)                |
+----------------------------------------------------+
```

- Focus: on open, focus moves to the dialog heading (`tabindex=-1`) so the description is read; focus is trapped inside; Tab order: heading, command, Copy, Check again, Go to sign-in page, Keep looking. Previous focus is stored and restored if the overlay closes without a reload.
- Draft preservation: the underlying DOM (Omnibar text, terminal input, forms) is not unmounted, cleared or re-rendered by the overlay; mutations in flight when the 401 arrived show whatever error their own surface already shows (surfaces render caught errors, for example `ExportBundleModal`'s `role="alert"` banner; there is no shared "Not saved" component: `grep -rn "Not saved" web-app/src` finds nothing, so none is assumed or added), and are not auto-retried; the overlay is the explanation.
- **(ADDITION, decided in, owned by Task 1.3.4c)** "Keep looking at the page" (and Escape) collapses the overlay to a persistent top bar `data-testid="session-expired-bar"`: "Session ended." plus a "Sign in again" button (`role=status`, warning tokens) so the user can still select and copy their draft out. Decision: while the overlay is open the page behind it is `inert` (modal dialog); once collapsed to the bar the page is **not** inert, so text can be selected and copied, and any control that mutates fails through its surface's own error display (every action would 401 again; UX-49 debounces the overlay itself). Without this, the only draft-recovery path is screenshots. The bar's button reopens the overlay.
- Check again: shows "Checking..." (`aria-busy`); on `authenticated:true` calls `window.location.reload()` once (clears 401/stream latches, ADR-003 #5) and the page returns to the same URL; on not-yet: `role=status` "Not signed in yet." ; on unreachable: "Can't reach the server" inline with the button re-enabled.
- Auto re-check on `focus`/`visibilitychange` (same as S1) so returning from the terminal needs no click.
- **Proxy variant** (status fetch returns non-JSON / proxy HTML): heading "Your workspace sign-in expired"; body "The proxy in front of Stapler Squad needs you to sign in again. Reloading discards anything you have not sent. Copy it first, then reload."; primary **Reload page**; secondary **Keep looking at the page**; no Stapler Squad command shown (it would not help).
- Method shown in the description when known ("You were signed in with a sign-in link").
- Debounce: multiple simultaneous 401s open one overlay; later ones do not re-announce.

Exit paths: Check again, Go to sign-in page (navigation to `/login?reason=expired&next=...`, drafts lost; labeled so), Keep looking (drafts recoverable), Reload (proxy variant). No path leaves the user without an explicit action.

Screen reader: `alertdialog` announces heading + description on open (`aria-labelledby`, `aria-describedby`); button names are specific ("Copy sign-in command", "Check again", "Go to sign-in page", "Keep looking at the page").

WCAG: 2.1.2 No keyboard trap (Escape and the explicit button leave); 2.4.3 focus order; 2.4.11 not obscured (dialog is centered, scrolls internally at 320px, max-height `100dvh - 2rem`); 1.4.10 reflow; 3.3.1/3.3.3 error identification with a suggested fix; 4.1.3.

---

## S9. Sign-out and confirmation

Entry points: chip menu "Sign out" (S5) and More-sheet "Sign out" (S6). The success metric is "one click", so there is **no pre-confirmation modal**; the confirmation is the observable result:

| Step | State | Presentation |
|---|---|---|
| 1 | Pressed | Item shows "Signing out..." and is `aria-disabled` (text stays full contrast); the menu stays open; sockets close |
| 2 | Success | Navigate with `router.replace("/login?reason=signed_out")`; login page shows the signed-out notice (S2, `role=status`): "You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged." Focus lands on the h1 |
| 3 | Failure (network or non-2xx) | Menu stays open; inline `role=alert` text under the item: "Couldn't sign out. Check your connection and try again." Item re-enabled. After a second consecutive failure add "Closing this tab and clearing site data also removes the cookie." (honest fallback) |
| 4 | Already signed out (stale tab) | `POST /auth/logout` is idempotent; same success path |

- Why no confirm modal: signing out is cheap to undo (re-run the command), a modal adds a click to the only shared-machine safety action; the cost of a mistaken sign-out is one command. **(ADDITION, decided out)**: no "Unsent draft will be lost" hint on Sign out; it would need the Omnibar's draft state read across a component boundary for an informational line, and a mistaken sign-out costs one command.
- The "revokes server-side" claim is made only where true (ADR-002); the notice says "ends the Stapler Squad session", not "signs you out everywhere".
- Other tabs: the BroadcastChannel hint makes them refetch and show the signed-out state; without it they update on focus.

Accessibility: failure text is `role=alert` and linked via `aria-describedby` to the button; success is announced by the login page's status notice; no focus is lost (focus goes to a defined target: h1).

---

## S10. "Register a passkey for this browser" prompt (Phase 2, flag off by default)

Location: `/account`, never on the login page and never as an auto-popup. Visible only when authenticated, `login_methods` includes `passkey`, and the browser supports passkeys. The flag-off state shows nothing (no disabled button, no teaser).

```
Account
 Passkeys
 +-----------------------------------------------------+
 | Sign in faster on this address                       |
 | Add a passkey so you don't need the command each      |
 | time you sign in at app.example.test.                 |
 | [ Add a passkey for app.example.test ]                |
 +-----------------------------------------------------+

 dialog (role=dialog aria-modal):
 +-----------------------------------------------------+
 | Add a passkey for app.example.test                   |
 | This passkey works only at app.example.test. It lasts |
 | until you remove it, and you can remove it on this    |
 | page. Your browser will ask for Face ID, Touch ID or  |
 | a security key.                                       |
 | [ Cancel ]                    [ Add passkey ]         |
 +-----------------------------------------------------+
```

States:
- Idle -> dialog -> "Waiting for your browser..." (button disabled text "Adding...", dialog stays open, `aria-busy`).
- Success: dialog closes, list shows the new row (S12), `role=status` "Passkey added for app.example.test"; focus moves to the new row's heading.
- `NotAllowedError`: dialog stays, plain note "Cancelled, try again." (no red).
- `SecurityError`: red alert "This address cannot use passkeys (the browser rejected the site name)."
- Server 400 origin mismatch: "This origin is not enabled for passkeys".
- Network failure: "Couldn't reach the server. Try again."
- Unsupported browser: the card text becomes "Passkeys need HTTPS and a passkey-capable browser" with no button.

Keyboard: opening moves focus to the dialog title; Escape = Cancel; Tab trapped; focus returns to the "Add" button on close. The hostname is shown verbatim from `window.location.hostname` (never a literal company name).

WCAG: 3.3.1/3.3.3, 2.1.2, 2.4.3, 4.1.3; the consequence text satisfies 3.3.4-style clarity for an account change.

---

## S11. Sign-in command text (condensed, CLI-facing)

Representative shape (illustrative only; the authoritative builder is `signInCommand.ts`, Task 1.3.1a, which must be the single source for S1, S7, S8):

```
# runs on the workspace; the printed link is opened in this browser
work ssh WORKSPACE_NAME -- '<mint-code-and-print-link command for https://<this-origin>/auth/local-login?code=...>'
```

Acceptance bullets:
- Single line when possible, no trailing newline; every dynamic piece is allowlisted, and the whole remote command is single-quoted once (`'` inside it would become `'\''`, but allowlisted pieces contain none); a hostile origin yields no command, a hostile label is ignored and the placeholder form is shown.
- Contains the allowlisted page origin, the allowlisted workspace label and the server's allowlisted `local_token_header_hint` (as `"$HOME/<hint>"`, default path plus a page note when absent) only; never `next`; contains no token or cookie value (ADR-006).
- `WORKSPACE_NAME` appears as a visibly highlighted placeholder until edited. It is a bare word with no shell metacharacter, so a command pasted with the placeholder unreplaced fails safely (unknown workspace) and never redirects or expands.
- The part after `--` is one single-quoted remote command (ADR-006 decision 2): pieces inside it are the bare allowlisted strings, never separately quoted, so there is no nested quoting level to break.
- The label must start with a letter or digit (a leading `-` could read as an option to `work ssh`); `^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`.
- A hostile label typed into the input is refused with the inline hint and the command keeps `WORKSPACE_NAME`; a hostile stored label is discarded on read. Only a failing page origin yields no command.
- The same string appears in S1, S7 and S8 (one builder, one test).
- Never logged or placed in a URL by the UI.

## S12. Account page per-origin passkey list (condensed, Phase 2)

```
 Passkeys
  Older passkey (address not recorded)   added Nov 3     [ Remove ]
  app.example.test                       added Nov 25    [ Remove ]
```

Zero credentials (flag on): the list is replaced by the line "No passkeys yet. Add one for this address above." (no empty list).

Acceptance bullets:
- Each row names its origin; rows without `rp_id` read "Older passkey (address not recorded)" (replaces the earlier "This device (LAN address)", which assumed the reader knew what the LAN address was).
- Zero credentials: "No passkeys yet. Add one for this address above." (UX-71).
- Removal in flight (UX-72): the Remove button reads "Removing..." with `aria-disabled` (full-contrast text), the row stays until the server confirms, a double activation sends one request; success removes the row and announces in the `role=status` message; failure keeps the row, re-enables the button and shows `role=alert` "Couldn't remove the passkey. Try again."
- Removing one origin leaves others and does not end the current session.
- Removing the last passkey warns: "All sessions will end. You can sign in again with the command."
- Remove buttons are named "Remove passkey for app.example.test".
- Row list is a `<ul>`; removal result is a `role=status` message.

---

## Cross-cutting behavior

- **Focus management summary**: login load -> h1; overlay open -> dialog heading, restore on close; menu close -> chip; sign-out success -> login h1; passkey dialog close -> trigger button.
- **Live regions**: exactly five, all persistent and polite unless noted: (1) login copy status (`role=status`), (2) login check status (`role=status`), (3) the expiry announcer `expiry-announcer` (S7; carries the two threshold messages and the one-time "Session extended until HH:MM"), (4) overlay check status (`role=status`), (5) sign-out failure (`role=alert`, shown only on failure). No ticking text lives in any of them.
- **Responsive**: wide (above 768px): chip + menu; at most 768px: More-sheet row; banner and overlay work at both; login card is single column at all widths.
- **Theme**: all colors via `vars.color.*`; dark and light checked in Axe. Warning uses `warningBg/warningText` (note: `successText` comment shows these tokens were contrast-tuned; verify the warning pair at 4.5:1 in dark).
- **Motion**: transitions only for opacity (150ms) and none under `prefers-reduced-motion`.
- **Copy tone**: plain, no exclamation marks, names which gate (Stapler Squad vs workspace proxy).
- **Analytics**: login/header controls follow existing `track` usage; not specified here beyond "no secrets in events".

## UX acceptance criteria

Testids and roles are the contract for Jest and Playwright. IDs are stable (UX-NN).

### Login, token mode (S1)
- UX-01: In token mode (`login_methods=["local_code"]`, unauthenticated) the page shows `getByRole("heading",{level:1,name:"Sign in to Stapler Squad"})`, an ordered list with 3 items (`getByRole("list")`), and `getByTestId("signin-command")`; `getByRole("button",{name:/register passkey/i})` and the text "setup URL printed in the server console" are absent.
- UX-02: The command block is `<pre tabIndex=0>`, reachable by Tab, wraps without horizontal page scroll at 320px width, and contains no token/cookie value (assert no `Bearer`, no 32+ hex characters).
- UX-03: `getByTestId("workspace-placeholder")` is visible until the "Workspace name" input (`getByLabelText("Workspace name")`) is filled; afterwards the typed value is in the command and in `localStorage`.
- UX-04: Pressing "Copy command" with clipboard available changes the label to "Copied" and `getByRole("status")` contains "Command copied"; focus stays on the button.
- UX-05: With `navigator.clipboard` undefined, pressing Copy selects the command text and shows "Press Ctrl/Cmd+C to copy"; no exception is thrown and no unhandled rejection occurs.
- UX-06: "Check again" while unauthenticated announces "Not signed in yet. Run the command, then open the link." in `role=status`, shows `aria-busy` only during the request, and keeps focus on the button.
- UX-07: When status flips to authenticated, a window `focus` event calls `router.replace` exactly once with the validated `next` (default `/`) with no click.
- UX-08: A user can reach the end of the flow in at most 3 explicit actions in the page (Copy, run/open link outside the page, return); the auto-check removes the need to press Check again.
- UX-09: On load the h1 has focus; the first Tab stop is the "Workspace name" input or Copy button (never the logo).
- UX-10: Under 600px width the phone line "On a phone? ..." is visible and all buttons are at least 44px tall.

### Login variants (S2) and passkey mode (S3)
- UX-11: `?reason=signed_out` shows "You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged." in `role=status`, and the sign-in steps remain.
- UX-12: `?reason=expired` changes the h1 to "Your session ended. Sign in again." and shows the steps; the page never redirects away.
- UX-13: `?error=invalid_code` shows an element `role=alert` with "That link expired or was already used. Links last 60 seconds and work once. Run the command again to get a new one."; an unknown code and an expired code produce identical text.
- UX-14: (replaced) `?error=rate_limited&retry_after=30` is not a supported variant and renders the invalid-code alert text (UX-13) with the steps visible; there is no rate-limited copy.
- UX-15: With `loadState=error`, `getByRole("heading",{name:"Can't reach the server"})` and a `getByRole("button",{name:"Retry"})` render, `router.replace` is never called, and no sign-in steps or passkey buttons render.
- UX-16: A status response whose content-type is HTML shows "Your workspace sign-in may have expired" with "Reload page" and "Retry" buttons.
- UX-17: Retry success replaces the panel with the correct mode view; retry failure re-announces "Still can't reach the server".
- UX-18: Every variant preserves a validated `next`; `//evil.example.test`, `/login` and `/auth/local-login?code=x` all fall back to `/`.
- UX-19: With `login_methods` absent and `has_credentials:true`, the page renders the existing "Sign in with Passkey" UI with no new elements besides focus styles (snapshot-equal text).
- UX-20: Phase 2 (`login_methods=["local_code","passkey"]`): both "Sign in with passkey" and the steps render; a `NotAllowedError` shows "Passkey did not work. Use the command instead." and no `role=alert` red box.
- UX-21: With `isSecureContext=false` or no `PublicKeyCredential`, no passkey button renders and "Passkeys need HTTPS and a passkey-capable browser" appears.

### Loading and redirects (S4)
- UX-22: While `loadState=loading` the page shows `role=status` "Checking auth status..."; after 8 seconds the text changes to "Still checking. The server is slow to respond." without navigating.
- UX-23: `!authEnabled` or `authenticated` triggers exactly one `router.replace` and never a second (no redirect loop with the 401 interceptor).
- UX-24: No auth component (chip, banner, overlay) renders when `!authEnabled`, and the chip slot reserves layout space while loading (no layout shift above 0.01 CLS in Playwright).

### Header chip and menu (S5)
- UX-25: With `method=local_code`, 2520s remaining, the chip is `getByRole("button",{name:"Signed in with sign-in link, expires in 42 minutes. Open account menu"})` with `aria-expanded="false"` and `aria-controls="auth-menu"` (no `aria-haspopup`, no `role=menu`), visible text containing "42m".
- UX-26: Remaining time renders as "Signed in" with no countdown when more than 48h remain or `method=token`.
- UX-27: Enter or Space opens `getByRole("group",{name:"Session"})` (the popover, id `auth-menu`) and sets `aria-expanded="true"`; focus stays on the chip; Tab moves to "Account" then "Sign out" in DOM order; Escape closes and returns focus to the chip; focus leaving the popover or a click outside closes it. No `role=menu` or `menuitem` exists.
- UX-28: The popover shows "Method: Sign-in link", "Expires 18:42 (in 42 min)" in the browser's local time format, "Account" and "Sign out".
- UX-29: At 540s remaining the chip text includes "9m" plus a warning icon and the label "Expires soon" (always, since the chip renders only above 768px), using `warningBg/warningText`; color is not the only indicator.
- UX-30: The chip's text node is not inside any `aria-live` region and updates at most once per minute (fake timers: 59 seconds produce no DOM change in the chip).
- UX-31: Above 768px the chip is visible; at 768px and below it is not rendered in the header (More sheet row is). At 769-899px an Account entry point exists (chip menu or nav link): no width has neither.
- UX-32: A failed periodic status refresh does not change the chip to signed-out and does not hide it (offline text: UX-73).
- UX-33: Chip and menu items have a visible `:focus-visible` ring with at least 3:1 contrast, and the chip is at least 32px tall (24px minimum by 2.5.8).

### More sheet (S6)
- UX-34: At 375px width with `method=local_code`, 2520s remaining, opening the More sheet shows `getByTestId("more-auth-row")` with "Signed in (link) - 42m" and "Expires 18:42", plus `getByTestId("more-signout")`.
- UX-35: The Sign out button is at least 44px tall; Escape closes the sheet; after Sign out the sheet closes.
- UX-36: Within 10 minutes of expiry the row uses warning styling and reads "Expires soon - 9m".
- UX-37: The row is hidden when `!authEnabled || !authenticated`; the standalone Account link remains.

### Expiry banner and live region (S7)
- UX-38: With `expires_in_seconds: 700` and fake timers, after 100s `getByTestId("expiry-banner")` appears with "Session ends in 10 minutes" and buttons "Show sign-in command" and "Dismiss"; focus does not move.
- UX-39: The announcer `getByTestId("expiry-announcer")` (`role=status`) changes text exactly twice for thresholds ("Session ends in 10 minutes", "Session ends in 2 minutes") and does not change on intermediate minutes; the only other text it can ever carry is the one-time "Session extended until HH:MM" after a re-authentication (UX-42).
- UX-40: Dismissing the 10-minute banner does not suppress the 2-minute banner; the chip stays in warning style.
- UX-41: "Show sign-in command" expands the command block (`aria-expanded=true`) containing the same string as `signInCommand` for the page (same builder as S1).
- UX-42: After a simulated 5-minute tab suspend and `visibilitychange`, status is re-fetched before the banner shows or the overlay opens; a refetch showing a later expiry hides the banner and announces "Session extended until HH:MM" once.
- UX-43: The banner never renders for `method=token` or more than 48h remaining, never covers a focused element (scroll-padding applied), and does not use a slide animation under `prefers-reduced-motion`.

### Expired overlay (S8)
- UX-44: A 401 on `/sessions/abc` opens `getByRole("alertdialog")` named "Your session ended at 18:42" with `aria-modal=true`, focus on the heading, the command, "Check again", "Go to sign-in page", and "Keep looking at the page"; `window.location` is unchanged.
- UX-45: Draft text "fix login bug" in the Omnibar is still in the DOM, unchanged, after the overlay opens and after "Keep looking at the page" collapses it to `getByTestId("session-expired-bar")`.
- UX-46: Tab cycles inside the dialog; Escape collapses to the bar (does not trap); the bar's "Sign in again" reopens the overlay with focus on the heading; focus is restored to the prior element when the overlay closes without reload.
- UX-47: When status returns `authenticated:true` the overlay (via Check again or the auto-check on `focus`) calls `window.location.reload` exactly once.
- UX-48: A non-JSON proxy response shows "Your workspace sign-in expired", "Reload page" and a warning that reloading discards unsent input, and does not show the Stapler Squad command.
- UX-49: Three simultaneous 401s produce exactly one overlay and one announcement.
- UX-50: "Go to sign-in page" navigates to `/login?reason=expired&next=<validated path>`.
- UX-51: At 320px width the dialog scrolls internally (no content cut off), and at 200% text zoom all controls remain reachable.

### Sign out (S9)
- UX-52: Choosing "Sign out" calls `doLogout` once, closes sockets, and navigates via `router.replace("/login?reason=signed_out")`; the login page focus is on the h1 and shows the signed-out `role=status` notice.
- UX-53: During the request the item reads "Signing out..." and is `aria-disabled`; a double activation produces one request.
- UX-54: On logout failure, `role=alert` "Couldn't sign out. Check your connection and try again." appears next to the item, the menu or sheet stays open, and the item is re-enabled; a second failure adds the clear-site-data fallback sentence.
- UX-55: Signing out an already-signed-out session (stale tab) lands on the login page with the same notice (no error shown).
- UX-56: Sign out is reachable in at most 2 clicks on desktop (chip, Sign out) and at most 2 taps on phones (More tab, then Sign out).

### Passkey registration prompt (S10) and list (S12), Phase 2 flag on
- UX-57: With the flag off (`login_methods` lacks `passkey`) `getByRole("button",{name:/add a passkey/i})` is absent from `/account` and nowhere appears on `/login` in token mode.
- UX-58: With the flag on and a token session, "Add a passkey for app.example.test" is present; the dialog states the passkey works only at that host, lasts until removed, and can be removed from this page.
- UX-59: `NotAllowedError` shows "Cancelled, try again." without a red alert; `SecurityError` shows "This address cannot use passkeys (the browser rejected the site name)."; a 400 origin mismatch shows "This origin is not enabled for passkeys"; raw DOMException text never appears.
- UX-60: Escape cancels the dialog, focus returns to the "Add" button; on success the dialog closes, `role=status` "Passkey added for app.example.test" is announced, and focus moves to the new list row.
- UX-61: The credential list labels rows by origin ("Older passkey (address not recorded)" when `rp_id` is absent); removing one leaves others and does not end the session; removing the last warns "All sessions will end. You can sign in again with the command."
- UX-62: The prompt is only reachable from Account (never an auto-popup) and unsupported browsers see "Passkeys need HTTPS and a passkey-capable browser" with no button.

### Command text (S11)
- UX-63: One `signInCommand` builder feeds S1, S7 and S8 (a test asserts string equality across the three), ends without a newline, contains no secret and never contains `next`; `signInCommand(origin, label?)` ignores an invalid or absent label and returns the `WORKSPACE_NAME` placeholder form, and returns `null` only for an origin that fails the allowlist; hostile labels (`'`, `$(id)`, backtick, newline, `;`, `"`, U+2019, U+FF07, a leading `-`, 64 characters, 10,000 characters) never appear in the output, and `sh -n` accepts every command the builder does produce.

### Accessibility (all surfaces)
- UX-64: `axe` reports zero WCAG 2.2 AA violations on `/login` (every variant in S2), the header with the chip menu open, the More sheet open, the banner expanded, and the overlay open, in light and dark themes.
- UX-65: All interactive controls added by this feature are keyboard-operable with a visible focus indicator (3:1) and a target of at least 24x24 CSS px (44px for phone controls); `login.css.ts`, `AuthIndicator.css.ts` and the banner/overlay styles define `:focus-visible` explicitly.
- UX-66: No text color is produced by opacity dimming; disabled/checking states keep 4.5:1 text contrast (checked on the "Checking..." and "Signing out..." states).
- UX-67: Exactly the five live regions enumerated under Cross-cutting exist and none contains a ticking countdown (Jest, automated); the screen-reader half, that a run announces fewer than three auth messages in a 12-minute pass through the warning window (2 thresholds plus any user-triggered result), is **Manual** (owner checklist check 6; announcement counts are not scriptable).
- UX-68: Under `prefers-reduced-motion: reduce` no auth surface animates position or size.
- UX-69: No dead end: for each state in S2, S7, S8 and S9 an automated test finds at least one enabled button or link whose activation changes the page state or navigates.

### Added in triad repair 1
- UX-70: With the token-mode page at 375px, the step-2 text offers the field `getByLabelText("Paste the sign-in link")` and a button "Open link"; pasting `https://<this-origin>/auth/local-login?code=abc123_-XYZ` and pressing it calls `assignLocation` once with exactly `/auth/local-login?code=abc123_-XYZ`; a link for another origin, another path, no code, a code with `&`, `#`, space or control characters, an over-256-character code, `javascript:alert(1)` or empty text calls nothing and shows the neutral hint "That doesn't look like a sign-in link from this page. Copy the whole link the command printed."; the pasted text is never stored, logged or put in a URL.
- UX-71: With the flag on and zero stored passkeys, `/account` shows "No passkeys yet. Add one for this address above." and no empty list.
- UX-72: Pressing Remove shows "Removing..." with `aria-disabled`, keeps the row until the server confirms, sends one request on a double activation; failure keeps the row and shows `role=alert` "Couldn't remove the passkey. Try again."
- UX-73: After a failed periodic refresh the chip's accessible name carries the hidden text "connection check failed, showing last known time", the popover shows "Couldn't refresh. Showing the last known time.", the More-sheet row's second line reads "Couldn't refresh, last known time", none of these is in a live region, and a later success removes them.
- UX-74: In `lightTheme` and `darkTheme`, `errorText` over the red tint composited on `cardBackground`, `textMuted` over `cardBackground` and `warningText` over `warningBg` are each at least 4.5:1, and the border token used on the command block, paste field, name input and chip is at least 3:1 over `cardBackground` (Jest on theme literals, `authContrastTokens.test.ts`).

### Open points to resolve before implementation
1. RESOLVED: `rate_limited` is dropped; the server has no limiter and the variant folds into the invalid-code copy (S2 table, UX-14).
2. RESOLVED: the "Keep looking at the page" collapse bar is kept and owned by plan Task 1.3.4c.
3. RESOLVED into tasks: plan Task 1.3.2b owns the chip's breakpoints (placed outside the `max-width: 1099px` and 768px hide rules), `:focus-visible` rules in `AuthIndicator.css.ts`, and the Account entry point at 769-899px (nav Account link removed only at 900px and above).
4. RESOLVED (measured, table under Confidence): `error` text on its tint fails (3.18 light, 4.13 dark) so notices use `errorText`; `textMuted` and the warning pair pass in both themes; `borderColor` and light `borderStrong` fail 3:1 so borders use `textMuted`. Guarded by UX-74. A real-eye dark-theme pass stays in the owner checklist (check 7).
6. If the ADR-005 fallback triggers, UX-08, 10, 24, 51, 55, 56 degrade to Manual; owner checklist check 8 (plan Task 1.4.3c) names them, and checks 6 and 7 add a screen-reader pass and a phone/320px pass.
5. The exact mint command and Coder `work ssh` form are owned by `signInCommand.ts`; S11 shows shape only.
