# UX Research: Scrollback Default Paging

## 1. Existing Scroll UI Surface

**Current state: mobile-only, invisible on desktop.**

The scroll-mode preference is exposed through two components:

- `ScrollModeChip` (`web-app/src/components/sessions/ScrollModeChip.tsx`): a button
  that opens `ScrollingPanel`. It renders only when `touchCapable` is true AND
  `visibleRows >= MIN_ROWS_FOR_OVERLAYS`. Desktop users have **no UI path** to change
  their scroll mode today.

- `ScrollingPanel` (`web-app/src/components/sessions/ScrollingPanel.tsx`): the actual
  per-terminal settings panel, shown inline or as an overlay. Its three options are:

  | Value  | Label                   | Description copy                                     |
  |--------|-------------------------|------------------------------------------------------|
  | `auto` | Auto (recommended)      | Routes by program type automatically.                |
  | `local`| Terminal history        | "xterm local scrollback…Use in a plain shell."       |
  | `tui`  | Page keys               | "Sends PgUp/PgDn…Use for Claude Code or tmux hist."  |

- `ScrollSourceIndicator` (`web-app/src/components/sessions/ScrollSourceIndicator.tsx`):
  shown while app-forwarded scrollback is active ("Viewing {program}'s own history").
  Uses `role="status" aria-live="polite"`.

**Gap for this feature:** The Settings > Appearance tab (four tabs: General, Config Files,
Appearance, Keyboard Shortcuts) does not include scroll mode at all. Adding it there is the
correct path so desktop users get access and the preference survives browser data clears.

---

## 2. Settings Page Patterns

**Direct pattern to follow: `InputModeSetting.tsx`.**

`web-app/src/components/settings/InputModeSetting.tsx` is a 3-way radio group
(Auto / Desktop / Touch) backed by localStorage. Its structure:

- `role="radiogroup"` on the container div with `aria-label="Terminal input mode"`
- One `<label>` per option containing a hidden `<input type="radio">` and visible text
- A per-option description paragraph linked via `aria-describedby`
- Comments apply immediately; no save button

`web-app/src/components/settings/TerminalSettings.tsx` follows the same pattern for
font size and cursor style, with the note "Changes apply immediately and are stored in
this browser."

**For a system-wide `config.json`-backed setting**, the pattern is to fetch the initial
value from the server via ConnectRPC (`GetSessionDefaults` or a new `GetTerminalDefaults`
RPC — see requirements.md Open Question 1) and then fall back to / seed the localStorage
store. The `scrollSettings.setOverride()` call already handles the client-side side;
the missing piece is a ConnectRPC write path and the initial seed on page load.

**Where to add it in the Settings page** (`web-app/src/app/settings/page.tsx`):
Under the Appearance tab, after `TerminalSettings` and before `PushNotificationSettings`.
Follow the `InputModeSetting` card pattern exactly (radio group, inline description, no
save button).

---

## 3. User Mental Model: Terminal History vs. Conversation History

**Two distinct things with an identical affordance (scroll/page-up button).**

| Concept                      | Mechanism                                | When active                                  |
|------------------------------|------------------------------------------|----------------------------------------------|
| Terminal history (tmux)      | `capture-pane` → snapshot of raw bytes   | Normal buffer, non-Claude programs           |
| Claude conversation history  | Forward PageUp/PageDown to Claude Code   | Alternate buffer, Claude Code, idle, 1 viewer|

The confusion arises because Claude Code uses the **alternate screen buffer** (`DECSET 1049`).
`DEFAULT_ROUTING_POLICY` in `scrollRouting.ts` already routes alternate-buffer sessions to
`tui-pgkeys` for drag gestures — but the `FeatureAppScrollForwardingClaude` flag being
off-by-default means the toolbar scroll button still triggers tmux `capture-pane`, which
gives a frozen snapshot of raw terminal bytes rather than navigating Claude Code's own
conversation history.

**Copy implication:** the label "Terminal history" is accurate for plain shells but
misleading for Claude Code, where users actually want "Claude conversation history."
The existing `ScrollingPanel` description copy already hints at this: "Use for Claude Code
or tmux history." No copy change is strictly needed, but the discovery path (feature
flag on + Settings section) makes the right default self-evident.

---

## 4. Transition / Discovery for Behavior Changes

**Use `SystemBanner`, not a toast.**

`web-app/src/components/ui/SystemBanner.tsx` is the right primitive:
- `severity: "info" | "warning" | "error"`, persistent until dismissed
- `role="alert" aria-live="polite"`, action buttons, `SystemBannerStack` for multiple
- Dismissal tracked in state (or localStorage for persistence across navigations)

**Reference implementation: `TmuxVersionMismatchBanner.tsx`**
(`web-app/src/components/system/TmuxVersionMismatchBanner.tsx`).
It polls for state, renders a `SystemBanner` with a "Got it" dismiss button and an
action button, and tracks dismissal in component state.

**Recommended banner for this feature:**

> Scroll behavior updated: Claude Code sessions now use page-key forwarding by default.
> `Go to Settings`  `Got it`

Render it in `RootShell.tsx` (the same level as `TmuxVersionMismatchBanner`), shown once
to users whose `scrollMode` was not explicitly set (i.e., previously relied on the
old tmux-capture default). Dismiss permanently via a `localStorage` key
`"scroll-paging-upgrade-dismissed"`. The "Go to Settings" action links to the
Settings > Appearance tab.

**When NOT to use a banner:** if the user has already set an explicit `scrollMode`
preference, they made an intentional choice — no banner needed.

---

## 5. Error States When AppScrollGate Fails

**Current behavior: silent fallback to tmux capture-pane.**

`AppScrollGate` in `session/instance/scroll_gate.go` / `instance_scroll_forward.go`
returns typed failure reasons:

| `ScrollGateFailure`           | Proto `ScrollBlockedReason`         | User-visible?       |
|-------------------------------|-------------------------------------|---------------------|
| `ScrollGateTooManyViewers`    | `MULTIPLE_VIEWERS`                  | Yes — edge case     |
| `ScrollGateUnsupportedPath`   | `UNSUPPORTED_STREAMING_PATH`        | No — config issue   |
| `ScrollGateNoCapability`      | `SCROLL_BLOCKED_REASON_UNSPECIFIED` | No — flag off       |
| `ScrollGateNotAltScreen`      | `SCROLL_BLOCKED_REASON_UNSPECIFIED` | No — wrong buffer   |
| `ScrollGateUnsafeStatus`      | `SCROLL_BLOCKED_REASON_UNSPECIFIED` | No — session state  |

Only `ScrollGateTooManyViewers` (someone else is also viewing this session) is a
user-visible failure that merits a message. All others are configuration or state
conditions the user cannot directly act on.

**Recommendation:** Keep silent fallback for all gate failures except `MULTIPLE_VIEWERS`.
For `MULTIPLE_VIEWERS`, show a brief inline message in `ScrollLoadingPill` style:
"Viewing from multiple browsers — using terminal history instead."
This is less disruptive than a banner and accurately describes the degraded state.

No permanent dismissal needed: the message clears automatically when the extra viewer
disconnects and the gate passes again.

---

## 6. Accessibility Patterns for Scroll Preference UI

**Follow `ScrollingPanel.tsx` exactly — it already has full accessibility.**

`ScrollingPanel` uses:
- `<fieldset>` + `<legend>` wrapping the radio group
- `<input type="radio">` per option with explicit `<label>` association
- Per-option description paragraphs linked via `aria-describedby` on each radio
- A live region announcer (`role="status" aria-live="polite"`) that fires
  `"{label} selected"` on change

The Settings section should follow `InputModeSetting.tsx`'s `role="radiogroup"` +
`aria-label` pattern (no `<fieldset>` needed in that context since it's a flat card, not
a grouped standalone panel).

**Keyboard behavior** (matches existing radio group conventions):
- `Tab` enters the group and focuses the selected option
- Arrow keys cycle within the group
- `Space` / `Enter` selects the focused option
- Setting applies immediately; no focus trap or confirm step needed

**Touch:** The existing `ScrollModeChip` / `ScrollingPanel` path remains for touch
users. The Settings path is an additional, non-redundant surface for desktop users and
for making the setting stick across browsers.
