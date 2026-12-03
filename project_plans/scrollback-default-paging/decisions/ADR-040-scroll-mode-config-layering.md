# ADR-040: Scroll-Mode Config Layering and Flag Default Flip

**Status**: Accepted
**Date**: 2026-11-19
**Deciders**: tstapler
**Related**: `project_plans/scrollback-default-paging/implementation/plan.md`

---

## Context

Stapler Squad's terminal scroll routing is controlled by `FeatureAppScrollForwardingClaude` (constant: `"terminal:app-scrollback-forwarding:claude"`). When this flag is on and `AppScrollGate` passes, PageUp/PageDown keystrokes are forwarded to Claude Code's own in-process history instead of invoking tmux capture-pane.

Before this ADR, the flag defaulted to `false`. The user's scroll-mode choice was stored only in `localStorage` under the key `terminal-scroll-override`. Two problems arose:

1. **Flag-off default hides the better UX**: New users always get tmux capture-pane scrollback even though Claude Code's native history navigation (`\x1b[5~`/`\x1b[6~`) is more functional for the conversation view.

2. **localStorage-only persistence does not survive browser clears or multi-machine use**: An operator who wants all users of their instance to default to a specific scroll mode cannot express that preference in `config.json`.

Additionally, a latent regression was identified: once the flag is on by default, a session viewed in multiple browser tabs triggers `ScrollGateTooManyViewers`, which previously was unreachable (flag was off), but would now produce a confusing BLOCKED toast.

Three layering approaches were considered for the config-backed scroll preference:

**Option 1 — localStorage only (status quo)**: The user's choice lives only in the browser. Simple, but doesn't survive clears or allow operator-level configuration.

**Option 2 — Server config replaces localStorage**: `config.json`'s `scroll_mode` is the single source of truth; `localStorage` is replaced entirely. Simple shape, but loses the per-user override capability — an operator setting `scroll_mode: local` would override every user's personal preference.

**Option 3 — Layered config (selected)**: Three layers in ascending priority: code default (`"auto"`) → server config (`config.json scroll_mode`) → localStorage explicit (non-`"auto"` value). The user's localStorage choice always wins; the server config seeds the default for a fresh browser or a cleared localStorage; the code default is the last resort.

---

## Decision

### 1. Flip `FeatureAppScrollForwardingClaude` default to `true`

Change the call site in `scrollbackResultForRequest` from `GetFeatureFlag(flag)` to `GetFeatureFlagWithDefault(flag, services.FeatureFlagDefault(flag))`, and set `Spec.Default = true` in `feature_flag_specs.go`. This ensures:
- Fresh installs without any persisted flag value get forwarding on.
- An operator who persisted `false` before this change is unaffected.

### 2. Fix the `ScrollGateTooManyViewers` regression before the flip

Add `&& gateFailure != instance.ScrollGateTooManyViewers` to the gate condition in `scrollbackResultForRequest`. When two viewers are connected to the same session, the scroll request silently falls through to the tmux-native fallback instead of producing a BLOCKED toast. This matches the pre-existing behavior for `ScrollGateNoCapability` (non-Claude sessions).

### 3. Add `ScrollMode string` to `SessionDefaults` and wire it through the proto and service layer

Add `scroll_mode omitempty` to `config/types.go`'s `SessionDefaults` struct. Add `string scroll_mode = 16` to `SessionDefaultsConfig` and `string scroll_mode = 14` to `UpdateGlobalDefaultsRequest` in the proto. Wire in `defaults_service.go`'s `sessionDefaultsToProto` and `UpdateGlobalDefaults`.

This gives the server a durable, operator-configurable scroll-mode preference exposed via the existing `GetSessionDefaults` / `UpdateGlobalDefaults` RPCs.

### 4. Extend `scrollSettings` with `setServerDefault` and implement config layering

Add `setServerDefault(value: ScrollOverride): void` to `ScrollSettingsStore`. The layering in `getOverride` becomes:

```
memoryOverride  (wins if set by setOverride)
  ?? storedExplicit  (localStorage value, only "local" or "tui" count — "auto" is treated as absent)
  ?? serverDefault  (set by useServerScrollDefault hook from GetSessionDefaults)
  ?? "auto"  (code default)
```

The hook `useServerScrollDefault` fetches `GetSessionDefaults` once per page load with a module-level `fetched` guard and calls `setServerDefault`.

---

## Consequences

**Positive**:
- Claude Code sessions get native in-process history paging by default without user configuration.
- Operators can configure a system-wide scroll preference in `config.json` that survives browser clears.
- Multi-tab users are unaffected (silent tmux fallback; no toast).
- The wheel handler override bypass (pitfall from research/pitfalls.md §5) is closed in the same PR.

**Negative / tradeoffs**:
- Existing users who preferred tmux capture-pane and had not set an explicit override see a behavior change. The `ScrollPagingUpgradeBanner` mitigates this by surfacing a one-time notice with a "Go to Settings" action.
- `SessionDefaults` gains another field. This is acceptable now; a `TerminalDefaults` refactor is deferred to when a second terminal preference field arrives (Approach C in plan.md).
- `useServerScrollDefault` fires one `GetSessionDefaults` RPC per page load (guarded by the `fetched` flag). This is the same RPC that `useStaleSessionConfig` already fires per-row, so the net addition at the module level is zero. The per-row dedup gap in `useStaleSessionConfig` is a pre-existing concern, not worsened here.

**Rollback**:
Any operator can persist `false` for the flag via Settings > Feature Flags or `config.json`'s `feature_flags` object to restore tmux-native behavior for all sessions.

---

## Alternatives Rejected

**Approach B — Feature-toggle RPC with client-only storage**: Would not survive `localStorage` clears or multi-machine use. Duplicates the existing feature-flag mechanism. Rejected.

**Approach C — New `TerminalDefaults` top-level config struct**: One field does not justify a new struct. Deferred to when a second terminal preference accumulates. Rejected for this iteration.

**Layering Option 2 — Server config replaces localStorage**: Loses per-user override granularity. An operator setting `"local"` would prevent users from opting into app forwarding. Rejected in favor of layered Option 3.
