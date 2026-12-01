# Requirements: Scrollback Default Paging

## Problem Statement

When Claude Code is running in a Stapler Squad terminal session, pressing the scroll/page-up toolbar
button currently defaults to tmux's native `capture-pane` scrollback. Claude Code uses the alternate
screen buffer (`DECSET 1049`), so the tmux capture gives a frozen snapshot of the terminal's raw
bytes rather than navigating Claude Code's own conversation history. The correct behavior — sending
`PageUp` / `PageDown` (`\x1b[5~` / `\x1b[6~`) directly to Claude Code so it pages through its own
in-process history — is already implemented behind `FeatureAppScrollForwardingClaude`
(`"terminal:app-scrollback-forwarding:claude"`) but is **off by default**.

Independently, the per-device scroll override (`scrollOverride.ts`) is stored in `localStorage` and
does not survive browser data clears or multiple browsers/machines using the same Stapler Squad
instance. Users want a system-wide, `config.json`-backed setting.

## Goals

1. **Default paging to PageUp/PageDown for Claude Code sessions.** Flip
   `FeatureAppScrollForwardingClaude` to on-by-default so the `AppScrollGate`-eligible sessions
   (Claude Code, alt-screen active, idle, one viewer) automatically use app-forwarded scrollback.

2. **Expose a system-wide scroll-mode preference.** Add a `scrollMode` field to
   `config.SessionDefaults` in `config/types.go` (or a top-level `TerminalDefaults` struct) that
   persists the user's preferred scroll routing (`"auto"`, `"tui"`, or `"local"`) in `config.json`.
   Surfaced via the existing Settings UI and readable by the client so it can seed the initial
   `ScrollOverride` without depending on `localStorage`.

3. **No regression on non-Claude-Code sessions.** The on-by-default flag must only activate when
   `AppScrollGate` passes (adapter-coverage check already limits it to Claude Code + alt-screen).
   Sessions that don't pass the gate continue using tmux capture-pane.

## Non-Goals

- Changing the drag / touch-scroll routing (already correct: `alternate` buffer → `tui-pgkeys` per
  `DEFAULT_ROUTING_POLICY`).
- Altering tmux `history-limit` or the `ScrollbackManager` rolling buffer.
- Supporting a per-session override UI beyond what already exists in the terminal toolbar.

## Acceptance Criteria

1. A new Claude Code session's scroll toolbar button uses PageUp/PageDown forwarding without any
   user action (no feature flag toggle required).
2. A user can set `sessionDefaults.scrollMode` in Settings (or `config.json` directly) to
   `"local"` to restore tmux capture-pane behavior globally.
3. The system-wide preference is read on page load, seeding `scrollSettings` before the first
   scroll interaction, and survives `localStorage` clears.
4. Sessions that do not pass `AppScrollGate` (non-Claude programs, normal-buffer sessions) are
   unaffected.
5. `make test` and `make quick-check` pass.
6. The `TerminalAppScrollForwardingClaudeFlagName` feature-flag spec description is updated to
   reflect the new default.

## Existing Code Map

| Concern | Location |
|---|---|
| Feature flag constant | `config/config.go` → `FeatureAppScrollForwardingClaude` |
| Flag default mechanism | `config/config.go` → `GetFeatureFlagWithDefault(name, defaultValue)` |
| Feature flag spec | `server/services/feature_flag_specs.go` → `TerminalAppScrollForwardingClaudeFlagName` |
| App-forward scroll path | `session/instance/instance_scroll_forward.go` → `ForwardScroll` |
| Scroll gate | `server/services/wsconn/connectrpc_websocket.go` → `AppScrollGate` |
| System-wide session defaults | `config/types.go` → `SessionDefaults` |
| Client-side override store | `web-app/src/lib/terminal/scrollOverride.ts` → `ScrollSettingsStore` |
| Scroll routing decision | `web-app/src/lib/terminal/scrollRouting.ts` → `decideScrollTarget` |
| Settings hook | `web-app/src/lib/hooks/useEffectiveScrollMode.ts` → `useScrollSettings` |
| Proto API for session defaults | `proto/session/v1/session.proto` → `GetSessionDefaults` RPC |

## Open Questions

1. Should `scrollMode` live under `SessionDefaults` (per-session override) or a new
   `TerminalDefaults` top-level struct (device-wide, independent of sessions)? The user's ask
   ("system-wide for their machine") suggests device-wide is more natural.
2. Should the client-side `scrollSettings` store fall back to the server-supplied default when
   `localStorage` has no value, or should the server always win over localStorage? A "server
   default, client override" layering seems right.
3. The `AppScrollGate` has an "exactly one connected viewer" constraint. Should the new default
   silently degrade to tmux capture when the gate fails, or surface a toast?
