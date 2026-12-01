# Architecture Research: scrollback-default-paging

**Agent**: Architecture Research, SDD Phase 2
**Date**: 2026-11-19
**Builds on**: `project_plans/app-scrollback-forwarding/research/architecture.md`

The prior analysis covers the forwarding gate itself (§1–8). This document answers the
four new questions this project introduces: config layering, proto/RPC contract, client
initialization, and flag-default flip. §5 gives the disposition.

---

## 1. Config layering: `config.json` scrollMode vs. `localStorage` scroll override

### Current per-device layer

`web-app/src/lib/terminal/scrollOverride.ts` owns the per-device preference. The
`ScrollOverride` type is `"auto" | "local" | "tui"`. It is stored in `localStorage`
under key `"terminal-scroll-override"`. The module-level singleton `scrollSettings`
(exported at `scrollOverride.ts:101`) serves all scroll consumers. `DEFAULT_SCROLL_OVERRIDE`
is `"auto"`. When the stored value is absent or unrecognized, `parseOverride` returns `"auto"`.

There is no server-side scalar "scroll preference" in `config.json` today. The
existing `SessionDefaults` struct (`config/types.go:519–538`) has no scroll-related
field, and the `FeatureAppScrollForwardingClaude` flag in `config.json` is a kill-switch,
not a default routing preference.

### Proposed layering rules

A new `scroll_mode` field in `config.json`'s `SessionDefaults` block would express the
*server operator's* desired default. The right precedence stack is:

| Priority | Source | Value when "wins" |
|---|---|---|
| 1 (highest) | `localStorage` explicit (non-`"auto"`) | User manually selected `"local"` or `"tui"` on this device |
| 2 | `config.json` `session_defaults.scroll_mode` | Operator-level default (`"tui"` to default all sessions to pgkeys forwarding) |
| 3 (lowest) | Code default | `"auto"` (current behavior: routing decided by alt-screen/mouse-tracking detection) |

This means: if a user has never touched the ScrollingPanel chip, the server's
`scroll_mode` applies. If the user has explicitly chosen `"local"` or `"tui"`, their
choice wins, regardless of the server setting.

**Where to enforce the precedence**: in `scrollOverride.ts`'s `createScrollSettings`,
`getOverride` currently returns `memoryOverride ?? parseOverride(readRaw(SCROLL_OVERRIDE_KEY))`.
The fallback chain becomes:
`memoryOverride ?? parseOverride(readRaw(SCROLL_OVERRIDE_KEY)) ?? serverDefault ?? DEFAULT_SCROLL_OVERRIDE`.
Since `parseOverride` already collapses anything unrecognized to `"auto"`, and `"auto"` is
the signal "not set by the user," the simplest implementation is a new `setServerDefault`
method on `ScrollSettingsStore` that stores the server-fetched value and is consulted only
when the localStorage result is `"auto"`. The `scrollSettings` singleton already has a
`subscribe`/notify pattern so the server default can land after first render without
re-architecting the store.

### Key file: `web-app/src/lib/terminal/scrollOverride.ts`

The `ScrollSettingsStore` interface at `scrollOverride.ts:18–25` needs one new method:
`setServerDefault(value: ScrollOverride): void`. This stores a module-level
`serverDefault: ScrollOverride | null` consulted by `getOverride` when the localStorage
result is `"auto"`.

---

## 2. Proto/RPC contract: `GetSessionDefaults`

### How `GetSessionDefaults` works today

`GetSessionDefaults` (`proto/session/v1/session.proto:381–382`) takes an empty
`GetSessionDefaultsRequest` and returns `GetSessionDefaultsResponse { defaults: SessionDefaultsConfig }`.
`SessionDefaultsConfig` (`session.proto:3001–3030`) has 15 fields (field numbers 1–15):
program, auto_yes, tags, env_vars, cli_flags, profiles, directory_rules, one_off_base_dir,
new_project_base_dir, max_auto_rework_iterations, max_concurrent_backlog_work_items,
stale_session_threshold_minutes, stale_session_notify_enabled, retry_policy, autonomous_max_turns.

All fields express session-creation defaults or limits — the response is what the client
uses to pre-populate settings forms and the Omnibar. Its shape is exactly right for
communicating "here is the system-wide default scroll routing mode the user starts from."

### Recommended change: add `scroll_mode` to `SessionDefaultsConfig`

A new `string scroll_mode = 16;` field in `SessionDefaultsConfig` is the right fit — no
new RPC needed. The field carries the server-configured default (`"auto"`, `"local"`,
or `"tui"`); absent/empty string means `"auto"` (backward-compatible with old clients
and old servers). The Go side adds a `ScrollMode string` field to `config/types.go`'s
`SessionDefaults`, serialized as `json:"scroll_mode,omitempty"`. The existing
`GetSessionDefaults` handler in `server/services/session_service.go` (or whichever
file implements it) maps this field through to the proto response in the same pattern
as `max_concurrent_backlog_work_items`.

**Why not a new RPC?** The RPC cost is not justified — this field has the same
initialization-time, single-fetch pattern as all other `SessionDefaultsConfig` fields.
Adding it to the existing message avoids a second round-trip and keeps the client's
"fetch defaults once" idiom intact.

---

## 3. Client initialization: seeding `scrollSettings.setServerDefault`

### Where `GetSessionDefaults` is called today

The four call sites are all component-mount hooks, not app-init:

| File | Context | When called |
|---|---|---|
| `GlobalDefaultsForm.tsx:60` | Settings page | On settings page mount |
| `ProfilesManager.tsx:77` | Profiles settings | On profiles page mount |
| `DirectoryRulesManager.tsx:83` | Directory rules settings | On directory rules mount |
| `OmnibarCreationPanel.tsx:315` | Creation dialog | On creation dialog open |
| `useStaleSessionConfig.ts:41` | Stale-session threshold | On SessionList mount |

None of these is early enough to seed `scrollSettings` before the first terminal render.
The earliest reliable call is `useStaleSessionConfig.ts:41`, which mounts with the
session list page — but only on that page.

### Recommended initialization strategy

Add a new `useServerScrollDefault` hook that:
1. Calls `GetSessionDefaults` once per app session (using a simple module-level
   "already-fetched" guard or a React context so it doesn't re-fire on every mount).
2. Calls `scrollSettings.setServerDefault(response.defaults.scrollMode ?? "auto")`.
3. Is mounted in the top-level app layout (or the existing `SessionListPage` layout),
   where it fires once before the first terminal is opened.

The key invariant: `setServerDefault` is a no-op after the user has explicitly set an
override (`memoryOverride != null` or `localStorage` has a non-`"auto"` value). It only
changes behavior for users who have never touched the scroll chip — exactly the "default"
semantics the config field expresses.

**Alternative path**: reuse the existing `useStaleSessionConfig` hook, which already calls
`GetSessionDefaults` on mount, and add the `setServerDefault` side-effect there. This is a
smaller diff (one new side-effect in one existing hook) but couples scroll initialization
to the stale-session-config hook, which is a unrelated concern. Worth considering given the
app currently lacks a true "app init" hook for client settings.

---

## 4. Flag default flip: `FeatureAppScrollForwardingClaude`

### Exact location

`server/services/wsconn/connectrpc_websocket.go:3328`:
```go
if p.writer != nil && config.LoadConfig().GetFeatureFlag(featureflags.TerminalAppScrollForwardingClaudeFlagName) {
```

`GetFeatureFlag` returns `false` for any absent key (all flags default to disabled,
`config/config.go:2070–2075`). `GetFeatureFlagWithDefault` (`config/config.go:2087–2093`)
falls through to the second argument only when the key is genuinely absent (never set),
while an explicit persisted `false` still opts back out.

### Minimal flip

Change the one call at `connectrpc_websocket.go:3328` from:
```go
config.LoadConfig().GetFeatureFlag(featureflags.TerminalAppScrollForwardingClaudeFlagName)
```
to:
```go
config.LoadConfig().GetFeatureFlagWithDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName, true)
```

**Test that must be updated**: `config/config_test.go:1340–1349`
(`TestConfig_GetFeatureFlag_should_ReturnFalse_When_AppScrollForwardingClaudeFlagNotSet`) asserts
the unset flag returns `false` via `GetFeatureFlag`. After the flip, the gating call uses
`GetFeatureFlagWithDefault(..., true)`, so the name-only test remains valid but a companion
integration test at `server/services/wsconn/connectrpc_websocket_test.go:3603` (the one that
says "doesn't touch p.instance at all when flag is off") should verify the flag's new
default-on behavior. The existing `feature_flag_service_ws_test.go` and `terminal_readonly_ws_test.go`
already test the explicit-on path; a new test asserting that an unset flag defaults to on
(and that an explicit `false` still gates it off) would complete the coverage.

**Comment to update**: `config/config.go:2041` says "Off by default, live-settable, never an env var."
Change to "On by default after the scrollback-default-paging flip; persist `false` to opt back out."

---

## 5. Disposition: Extend as-is via existing seams

The prior analysis (§7) recommends "Extend as-is, via a new seam" for the forwarding
gate in `connectrpc_websocket.go`. That verdict applies unchanged to the scroll-forwarding
callback dispatch.

For the new config/client pieces this project adds:

- **`config/types.go` `SessionDefaults`**: pure field addition, no refactoring. The
  existing nil-map initialization in `config.go:943–951` already initializes the struct;
  `ScrollMode string` needs no special init. Extend as-is.
- **`SessionDefaultsConfig` proto**: field 16 addition, backward-compatible. Extend as-is.
- **`scrollOverride.ts` `ScrollSettingsStore`**: the `setServerDefault` method is a new
  slot on an existing interface. All implementations (the real store and test doubles
  created via `createScrollSettings`) need the method. The interface is small (5 methods
  today) and changing it won't cascade — the only production implementation is the
  module-level `scrollSettings` singleton; the test double in
  `ScrollingPanel.test.tsx:6` (via `createScrollSettings`) gets the method for free
  since it uses the same factory. Extend as-is.
- **Flag-default flip (`GetFeatureFlagWithDefault`)**: 1-line change at one call site.
  Extend as-is; the machinery already exists.

No hotspot, no SOLID violation, no refactor-first gate. All four changes fit into existing
seams with no structural rework.

---

## 6. Concrete integration-point summary

| Need | File:line | Current shape | Change |
|---|---|---|---|
| Server config field | `config/types.go:519` `SessionDefaults` | 10 fields, no scroll | Add `ScrollMode string \`json:"scroll_mode,omitempty"\`` |
| Proto field | `proto/session/v1/session.proto:3001` `SessionDefaultsConfig` | Fields 1–15 | Add `string scroll_mode = 16;` |
| Handler mapping | `server/services/session_service.go` (GetSessionDefaults impl) | Maps struct fields → proto | Copy `ScrollMode` to proto field 16 |
| Flag gate | `server/services/wsconn/connectrpc_websocket.go:3328` | `GetFeatureFlag(...)` → off by default | `GetFeatureFlagWithDefault(..., true)` |
| Client store | `web-app/src/lib/terminal/scrollOverride.ts:18` `ScrollSettingsStore` | 5 methods, localStorage only | Add `setServerDefault(value: ScrollOverride): void` |
| Client init | New `useServerScrollDefault` hook or side-effect in `useStaleSessionConfig.ts:41` | — | Fetch `GetSessionDefaults`, call `scrollSettings.setServerDefault(...)` |
| Test updates | `config/config_test.go:1346`, `connectrpc_websocket_test.go:3603` | Assert flag defaults false / gate off | Update for new default-on behavior |
