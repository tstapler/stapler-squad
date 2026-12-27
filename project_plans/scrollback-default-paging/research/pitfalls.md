# Scrollback Default Paging — Pitfalls Research

## 1. Multi-Tab Regression (High Severity)

**Current behavior (flag OFF):** `scrollbackResultForRequest` at
`server/services/wsconn/connectrpc_websocket.go:3328` short-circuits on the
flag check and falls straight through to tmux-native `capture-pane`. A user
with two tabs open gets silent, correct tmux scrollback.

**After flag flip (flag ON by default):** The pre-check
`gateFailure != instance.ScrollGateNoCapability` passes for any Claude session
(it has a registered ScrollAdapter), so `ForwardScroll` is called even when
`subscriberCount > 1`. Inside `ForwardScroll`, `AppScrollGate` returns
`ScrollGateTooManyViewers`; `scrollForwardGateOutcome` returns
`(BLOCKED, MULTIPLE_VIEWERS, true)`. Because `ferr == nil`, the caller
returns an `AppScrollResult` — the tmux fallback at line 3347 is never reached.

The client receives an `AppScrollbackResponse` with `Outcome=BLOCKED,
BlockedReason=MULTIPLE_VIEWERS` and shows the toast:
> "Can't browse `[session]`'s history right now — another viewer is connected.
> Close other tabs or sessions viewing this session to enable it."

**This is a visible regression.** Users who currently get silent scrollback in
multi-tab workflows will instead see a warning toast on every scroll-up gesture
in an alt-screen session. The tmux fallback that worked before is unreachable
once the flag is on.

**Mitigation options:**
- Implement a session-level scroll preference that falls back to tmux when
  `TooManyViewers` (instead of showing the toast) — Surface 5 of the existing
  ux.md spec already anticipates a "not available" path.
- Or fall through to tmux-native on `TooManyViewers` specifically in
  `scrollbackResultForRequest` before returning the BLOCKED result.

---

## 2. Busy Session: Wrong Toast Copy (Medium Severity)

**Current behavior (flag OFF):** When Claude is processing, the tmux
`capture-pane` fallback runs silently and returns whatever history is available.

**After flag flip:** `AppScrollGate` returns `ScrollGateUnsafeStatus` for a
session whose `DetectedStatus` is `StatusProcessing`, `StatusNeedsApproval`,
`StatusExecuting`, etc. `mapGateReason` at
`session/instance/instance_scroll_forward.go:138` maps `ScrollGateUnsafeStatus`
to `SCROLL_BLOCKED_REASON_UNSPECIFIED` (same bucket as `ScrollGateNotAltScreen`,
`ScrollGateNoActiveController`). The client then shows:
> "Can't browse `[session]`'s history right now — another viewer is connected."

That copy is wrong when the actual reason is a busy session, not multiple
viewers. The `SCROLL_BLOCKED_REASON_UNSPECIFIED` case falls through to the same
branch as `MULTIPLE_VIEWERS` in `blockedToastCopy`
(`web-app/src/components/sessions/TerminalOutput.tsx:125`).

**Mitigation:** Add a dedicated `ScrollBlockedReason` enum value for
`UnsafeStatus` / busy-session and a distinct toast string
(e.g. "Scroll-forwarding isn't available while this session is active").

---

## 3. Alt-Screen Detection: False Negatives on Cold Connect (Low-Medium Severity)

`altScreenActiveForSnapshot` (`connectrpc_websocket.go:227`) logic:
1. If `GetAltScreenActive()` → return true (live-tracked value from snapshot).
2. Else if `GetAltScreenBootstrapped()` → return false (confirmed not in alt-screen).
3. Else → call `IsAlternateScreenActiveBootstrap()` (live tmux `#{alternate_on}` query).

The cold-connect case (step 3) issues one live tmux query and stores the result
via `SetAltScreenActiveBootstrap`. After that, `ObserveAltScreenTransition`
(`instance.go:799`) keeps the tracked value current as PTY output flows through.

The false-negative window is **between session start and the first viewer
connection**: if Claude Code is already in its fullscreen conversation view but
no viewer has connected yet, the alt-screen tracker starts at its zero-value
default (`false`). The bootstrap query happens at first connect and corrects
it. This is a brief window, not a persistent error.

A more structural false-negative would arise if the PTY output pipeline misses
a DEC private mode escape (the `\x1b[?1049h`/`?47h`/`?1047h` sequences that
toggle alt-screen) due to buffering or a dropped chunk — but `altScreenTracker`
observes raw PTY bytes from the control-mode output stream, which is the same
stream Claude Code writes to, so there is no known gap there.

**Verdict:** Existing bootstrap logic handles the cold case correctly. No new
false-negative risk from the flag flip itself.

---

## 4. Config Migration: `SessionDefaults.ScrollMode` Field (Low Severity)

`config/types.go:519–538` shows that all existing `SessionDefaults` fields use
`json:",omitempty"` with value types (string, bool, slice, map). Go's
`encoding/json` unmarshaller sets missing fields to their zero values and
ignores unknown keys by default. A new `ScrollMode string` field with
`json:"scroll_mode,omitempty"` will:

- Unmarshal correctly from any existing `config.json` that lacks the key
  (zero value = `""`, treated as "unset/default").
- Serialize with `omitempty`, so existing files are not dirtied on a save-and-reload
  cycle unless the field is explicitly set.

**No migration code or version bump is required.** The pattern is identical to
how every other optional `SessionDefaults` field works today.

---

## 5. localStorage scrollOverride vs. Server Config: Not Orthogonal for Alt-Screen (Medium Severity)

`scrollOverride.ts` persists `"auto"`, `"local"`, or `"tui"` per device in
`localStorage`. `decideScrollTarget` in `scrollRouting.ts:59` returns
`"xterm-local"` immediately when `override === "local"`, bypassing the
routing-policy alt-screen rule.

**Key finding:** `override = "local"` controls the routing of *drag/wheel
gesture events* inside `TerminalOutput.tsx`, but it does **not** suppress the
alt-screen `ScrollbackRequest` path. The wheel handler at `TerminalOutput.tsx:1504`
directly checks `altScreenActiveRef.current && deltaY < 0` and calls
`triggerAltScreenScrollUp()` unconditionally — it does not read `scrollOverride`.
Likewise, gesture-drag touch events routed through `onAltScreenScrollUp` also
call `triggerAltScreenScrollUp` directly.

So a user who has manually set localStorage to `"local"` to force xterm-local
scrollback on drag will **still** have their alt-screen wheel-up events trigger
a `ScrollbackRequest` RPC. After the flag flip, they will receive the same
BLOCKED toast (or forwarded PageUp) as any other user.

**This is not a "localStorage silently nullifies the server change" problem; it
is the reverse**: localStorage `"local"` does not protect the user from the new
server-side behavior. If the goal is to let users opt out at the client side,
the wheel handler in `TerminalOutput.tsx:1504` needs to also check the
`scrollOverride` before calling `triggerAltScreenScrollUp`.

---

## 6. Duplication Gates: Negligible Risk

**Go `dupl` gate:** A single new field added to `SessionDefaults` in
`config/types.go` is a struct definition change, not duplicated code blocks. The
`dupl` gate flags new duplicated logic paths (threshold: `--new-from-rev=origin/main`
diff only). No duplication risk.

**Web `jscpd` gate:** The `scrollMode` server-config field has no web-app
counterpart today (there is no Settings UI for it yet). No new TypeScript code
is introduced by adding it to the Go struct. No jscpd threshold impact.

---

## Summary

| Pitfall | Severity | Trigger | Existing fallback? |
|---|---|---|---|
| Multi-tab users see BLOCKED toast instead of tmux scrollback | High | `subscriberCount > 1` | No — tmux path is unreachable once flag is on |
| Busy-session toast shows wrong copy ("another viewer") | Medium | `ScrollGateUnsafeStatus` | No — same code path, wrong string |
| Alt-screen false negative on cold connect | Low | Brief window at first connect | Yes — bootstrap query self-corrects |
| Config migration for new `scroll_mode` field | None | Existing JSON omitempty pattern | N/A |
| localStorage `"local"` does not suppress alt-screen ScrollbackRequest | Medium | Alt-screen wheel events bypass override check | No |
| Duplication gates (dupl / jscpd) | None | Struct field addition | N/A |
