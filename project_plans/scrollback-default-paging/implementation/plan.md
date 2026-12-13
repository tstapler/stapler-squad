# Implementation Plan: Scrollback Default Paging

**Feature**: Enable PageUp/PageDown forwarding by default for Claude Code sessions, with a system-wide `config.json`-backed scroll-mode preference
**Date**: 2026-11-19
**Status**: Ready for implementation
**ADRs**: ADR-040 (decisions/ADR-040-scroll-mode-config-layering.md)

---

## Creative Pass — Approaches Considered

Three approaches were evaluated before committing to this plan.

**Approach A — Minimal extension (selected).** Flip the existing feature flag's default via `GetFeatureFlagWithDefault(..., true)` and add one `scroll_mode` string field to the existing `SessionDefaults` struct. `scrollSettings` gains a `setServerDefault` method; `GetSessionDefaults` already delivers the value. Strength: smallest diff, reuses five existing seams. Weakness: `SessionDefaults` grows one more field (acceptable now; refactor to `TerminalDefaults` later if the struct becomes crowded).

**Approach B — Feature-toggle RPC.** Expose a dedicated `ToggleFeature` RPC and store the choice purely on the client. Strength: simpler proto shape. Weakness: does not survive `localStorage` clears; duplicates the feature-flag mechanism already present.

**Approach C — New `TerminalPreferences` top-level config struct.** Introduce a dedicated struct and two new RPCs. Strength: clean separation of concerns. Weakness: unnecessary abstraction for one field; deferred to a future refactor once more terminal preferences accumulate.

Approach A was chosen. Approaches B and C are recorded in the Pattern Decisions table.

---

## Domain Glossary

| Term | Definition | Notes |
|------|-----------|-------|
| `AppScrollGate` | Four-check predicate (`session/instance/scroll_gate.go`) that determines whether a scroll keystroke can safely be forwarded to Claude Code | Checks: adapter coverage, alt-screen active, idle status, single viewer |
| `ScrollGateFailure` | Closed `int` enum classifying why `AppScrollGate` rejected a request | Values: `ScrollGateOK`, `ScrollGateNoCapability`, `ScrollGateNotAltScreen`, `ScrollGateNoActiveController`, `ScrollGateUnsafeStatus`, `ScrollGateUnsupportedPath`, `ScrollGateTooManyViewers` |
| `ForwardScroll` | Sends `\x1b[5~` (PageUp) via `SendInputViaControlMode` into Claude Code's alt-screen session | Lives in `session/instance/instance_scroll_forward.go` |
| `ScrollOverride` | The user's explicitly chosen routing mode: `"auto"`, `"local"` (tmux capture-pane), or `"tui"` (app-forwarded PageUp/Down) | Persisted in `localStorage` by `scrollSettings` |
| `ScrollTarget` | The resolved routing decision after consulting mode and override: `"xterm-local"` or `"tui-pgkeys"` | Produced by `decideScrollTarget` in `scrollRouting.ts` |
| `scrollSettings` | Module-level `ScrollSettingsStore` singleton; source of truth for override and gesture-scroll in the browser | `web-app/src/lib/terminal/scrollOverride.ts` |
| `ScrollSettingsStore` | Interface exposing `getOverride`, `setOverride`, `getGestureScroll`, `setGestureScroll`, `subscribe` — and after this feature, `setServerDefault` | |
| `ServerDefault` | The `scrollMode` value read from `config.json` via `GetSessionDefaults`, seeded into `scrollSettings.setServerDefault` before first interaction | Wins over the `"auto"` code default; loses to any explicit `localStorage` value |
| `SessionDefaults` | Top-level config struct (`config/types.go:519`) persisted in `config.json`; holds operator-level preferences for new sessions | Adding `ScrollMode string` here is the config-layer anchor for this feature |
| `scrollbackResultForRequest` | Shared helper in `connectrpc_websocket.go` that decides tmux-native vs. `ForwardScroll` path | The function where the flag check and multi-tab gate live |
| `TooManyViewers` | `ScrollGateTooManyViewers` failure: `subscriberCount > 1` — falls back to tmux-native and sets `too_many_viewers: true` in `ScrollbackResponse` so the client can show an inline indicator | Preserves no-toast contract; shown as a `ScrollLoadingPill`-style inline message on the frontend, auto-clearing when the extra viewer disconnects |
| `FeatureAppScrollForwardingClaude` | Constant `"terminal:app-scrollback-forwarding:claude"` in `config/config.go`; gates the entire `scrollbackResultForRequest` forward path | This feature flips its `Spec.Default` from `false` to `true` |

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|-----------|---------------|--------|---------------------|--------|
| Flag default | Config Value Object w/ default via `GetFeatureFlagWithDefault` | PoEAA Special Case | None — the helper already exists | The registry `Spec.Default` field is the canonical default; call site reads it via `FeatureFlagDefault` |
| Config layering | Chain of Responsibility: code default → server config → localStorage explicit | GoF Behavioral | Merge-on-load at startup | CoR lets the server default arrive late (after first render) and still win without re-architecting the store |
| `setServerDefault` on store | Interface extension (new method on existing interface) | Interface Segregation | New `options` field on `createScrollSettings` | Keeps factory signature stable; callers that only read the override are unaffected |
| `useServerScrollDefault` hook | Custom Hook (React Adapter, one-time effect) | PoEAA Service Layer | Embedding in `useStaleSessionConfig` | Keeps concerns separate; `useStaleSessionConfig` already has a dedup debt note; don't add to it |
| Scroll-mode Settings UI | Composite (button-row radio group) | GoF Structural | Toggle / `<select>` | Exact pattern of `InputModeSetting.tsx`; 3 choices map cleanly to labelled buttons |
| Discovery banner | Notification Object dismissed per localStorage key | PoEAA Special Case | Toast (ephemeral) | A one-time behavior-change notice should persist across navigations until acknowledged |
| `TooManyViewers` fallback | Guard Clause added before the existing forward path | Refactoring (Fowler) | Switch exhaustive | Single-line guard; keeps `scrollbackResultForRequest` readable with zero structural change |
| `scrollMode` placement | Field on existing `SessionDefaults` struct | YAGNI | New `TerminalDefaults` struct (Approach C) | One field does not justify a new struct; refactor when a second terminal preference arrives |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|------|----------------|--------------|----------------|
| `scrollbackResultForRequest` gate logic | `ScrollGateTooManyViewers`, `ScrollGateNotAltScreen`, and `ScrollGateUnsafeStatus` paths call `ForwardScroll` → BLOCKED toast | Fix in Story 1.1.1 (before flag flip) | All three cause unwanted BLOCKED toasts after the default flip; guard all three to tmux-native fallback as silent paths — same contract as `ScrollGateNoCapability` |
| Wheel handler override bypass | `altScreenActiveRef.current && deltaY < 0` ignores `scrollOverride`; same in `onAltScreenScrollUp` gesture-drag path | Fix in Story 2.2.1 | Pitfall #5 from research; medium severity; closes a logical hole in the routing decision for both wheel and touch inputs |
| Feature flag description copy | "Default: off" in `feature_flag_specs.go` | Update in Story 1.1.2 | AC-6 explicitly requires the description to reflect the new default |
| `SessionDefaults` struct — growing length | Each new field increases struct coupling | Extend as-is; defer `TerminalDefaults` refactor | Research build-vs-buy.md §1 recommends extend; refactor when a second terminal preference field arrives |
| `useStaleSessionConfig` per-row dedup gap | 46+ identical `GetSessionDefaults` calls on first render | Out of scope | Pre-existing; noted in its own file comment; not worsened by this feature |

---

## Migration Plan

No schema or data migration required. `scroll_mode` is a new `omitempty` string field in `SessionDefaults` — absent in existing `config.json` files, which is indistinguishable from `""` (the code default `"auto"`). Proto field 16 in `SessionDefaultsConfig` and field 14 in `UpdateGlobalDefaultsRequest` are new; existing clients that do not send them receive the zero-value, which the server treats as "unset / keep existing".

---

## Observability Plan

- **Logs**: No new log lines needed. Existing `log.Error` in `scrollbackResultForRequest` on `ForwardScroll` failure already fires; the new `TooManyViewers` guard falls through to tmux with `too_many_viewers: true` in the `ScrollbackResponse` (surfaces as an inline frontend indicator; no server log by design).
- **Metrics**: No new Atlas metrics. The existing `ipc.server.call` counter on `ScrollbackRequest` already captures volume; the split between `ScrollbackResponse` and `AppScrollbackResponse` proto types already shows the tmux-vs-forward routing in production.
- **Alerts**: None needed; this is a non-critical UX improvement. If forwarding regresses after the flip, `AppScrollbackResponse` traffic drops to zero in Atlas and the `ipc.server.call` baseline for the endpoint is unchanged.

---

## Risk Control

- **Feature flag**: `FeatureAppScrollForwardingClaude` default flips to `true` via `Spec.Default`. An operator who wants to revert runs `stapler-squad feature set terminal:app-scrollback-forwarding:claude false` (or sets it in Settings > Feature Flags); `GetFeatureFlagWithDefault` returns `false` for an explicit persisted `false`, restoring tmux-native for all sessions.
- **Rollback procedure**: Persist `false` for the flag via the Settings UI or config JSON. The `scrollMode` config field is ignored by the client when the flag is off (the wheel-handler fix and store seeding are client-only quality improvements independent of the flag).
- **Staged rollout**: No staged rollout needed. The gate (`AppScrollGate`) already limits forwarding to Claude Code + alt-screen + idle + single-viewer. Non-Claude sessions, multi-viewer sessions, and sessions where Claude is busy are unaffected by the flag flip.

---

## Unresolved Questions

None. All open questions from requirements.md were resolved by research.

---

## Dependency Visualization

```
Phase 1 (Backend)
  Story 1.1.1 ─── Fix NotAltScreen/TooManyViewers/UnsafeStatus guard ──┐  ← MUST precede 1.1.2
  Story 1.1.2 ─── Flip flag default + update spec description ──────────┤  ← depends on 1.1.1
  Story 1.2.1 ─── Add ScrollMode to SessionDefaults + proto ────────────┤
  Story 1.2.2 ─── Wire scroll_mode in defaults_service.go ──────────────┘
                                                     │
Phase 2 (Frontend)                                   ▼
  Story 2.1.1 ─── Add setServerDefault to ScrollSettingsStore ─────────┐
  Story 2.1.2 ─── useServerScrollDefault hook ──────────── (needs 2.1.1)┤
  Story 2.1.3 ─── Mount hook in RootShell ─────────────── (needs 2.1.2) ┤
  Story 2.2.1 ─── Fix wheel handler override bypass ────────────────────┤
  Story 2.3.1 ─── ScrollModeSetting UI component ───────────────────────┤
  Story 2.4.1 ─── ScrollPagingUpgradeBanner ─────────────────────────── ┤
  Story 2.5.1 ─── MULTIPLE_VIEWERS inline indicator ──── (needs 1.1.1b) ┘
                                                     │
Phase 3 (Tests + CI)                                 ▼
  Story 3.1 ─── Go tests (gate + config)
  Story 3.2 ─── TypeScript tests (store + UI)
  Story 3.3 ─── make quick-check green
```

---

## Phase 1: Backend

### Epic 1.1: Flag Flip with Regression Guard

**Goal**: Flip `FeatureAppScrollForwardingClaude` to on-by-default, guarded against the `TooManyViewers` toast regression that would otherwise affect multi-tab users.

---

#### Story 1.1.1: Silence `TooManyViewers`, `NotAltScreen`, and `UnsafeStatus` to tmux-native fallback

**As a** user, **I want** the scroll button to silently use tmux capture-pane when the session is in normal-buffer mode, is busy, or has multiple viewers, **so that** I do not see a confusing BLOCKED toast when the new flag default activates.

**Acceptance Criteria**:
- When `scrollbackResultForRequest` runs with the flag on and `AppScrollGate` returns `ScrollGateTooManyViewers`, the function falls through to the `p.fallback` tmux-native path, never calling `ForwardScroll`.
  - *Given* two WebSocket sessions are open to the same session and `FeatureAppScrollForwardingClaude` is `true`, *When* a scroll-up is requested, *Then* the response is a `ScrollbackResponse` (tmux content), not an `AppScrollbackResponse` with `BLOCKED`.
- When `AppScrollGate` returns `ScrollGateNotAltScreen` (session in normal-buffer mode — Claude exited its TUI, session is at a bash prompt, or Claude has not entered alt-screen yet), the function falls through to the tmux-native path.
  - *Given* `altScreen == false` and the flag is `true`, *When* a scroll-up is requested, *Then* the response is a `ScrollbackResponse` (tmux content), not an `AppScrollbackResponse` with `BLOCKED`. This directly implements AC-4: "Sessions that do not pass AppScrollGate (non-Claude programs, normal-buffer sessions) are unaffected."
- When `AppScrollGate` returns `ScrollGateUnsafeStatus` (Claude is currently processing — session is busy), the function falls through to the tmux-native path.
  - *Given* the session status is not idle and the flag is `true`, *When* a scroll-up is requested, *Then* the response is a `ScrollbackResponse` (tmux content), not an `AppScrollbackResponse` with `BLOCKED`.
- Existing behavior for `ScrollGateUnsupportedPath` (the `-1` sentinel) is unchanged — it still reaches `ForwardScroll` for its typed BLOCKED reason.
  - *Given* `subscriberCount == -1` (PathLegacyPerConnection), *When* a scroll-up is requested with the flag on, *Then* `ForwardScroll` is called and returns `AppScrollbackResponse` with `SCROLL_BLOCKED_REASON_UNSUPPORTED_PATH`.
- When `ScrollGateTooManyViewers` triggers, `ScrollbackResponse.too_many_viewers` is set to `true` and the tmux content is returned (not an error or BLOCKED).
  - *Given* two WebSocket sessions are open to the same session and the flag is `true`, *When* a scroll-up returns a `ScrollbackResponse`, *Then* `response.too_many_viewers == true`.

**Files**:
- `server/services/wsconn/connectrpc_websocket.go` (modify `scrollbackResultForRequest`)
- `proto/session/v1/session.proto` (add `too_many_viewers` field to `ScrollbackResponse`)

##### Task 1.1.1a: Add `TooManyViewers`, `NotAltScreen`, and `UnsafeStatus` guard clauses [XS]

In `scrollbackResultForRequest` (line ~3328), extend the existing gate-failure condition from:

```go
if _, gateFailure, _ := instance.AppScrollGate(p.instance, p.subscriberCount); gateFailure != instance.ScrollGateNoCapability {
```

to also exclude `ScrollGateTooManyViewers`, `ScrollGateNotAltScreen`, `ScrollGateUnsafeStatus`, and `ScrollGateNoActiveController`:

```go
if _, gateFailure, _ := instance.AppScrollGate(p.instance, p.subscriberCount); gateFailure != instance.ScrollGateNoCapability && gateFailure != instance.ScrollGateTooManyViewers && gateFailure != instance.ScrollGateNotAltScreen && gateFailure != instance.ScrollGateUnsafeStatus && gateFailure != instance.ScrollGateNoActiveController {
```

Add a comment explaining the contract: `NoCapability`, `TooManyViewers`, `NotAltScreen`, `UnsafeStatus`, and `NoActiveController` all fall through silently to the tmux-native path. Only `UnsupportedPath` reaches `ForwardScroll` for its typed BLOCKED reason (it represents a configuration the caller deliberately routes through the forward path for diagnostics).

`NoActiveController` is a transient state (the status controller hasn't started yet — normal for sessions that just created) and must silently fall back to tmux-native, not produce a BLOCKED/UNSPECIFIED toast. The gate transitions to `ScrollGateOK` or `ScrollGateUnsafeStatus` once the controller registers.

Additionally, when the tmux fallback path runs specifically due to `ScrollGateTooManyViewers`, set `TooManyViewers: true` on the resulting `ScrollbackResponse` before returning. Unlike `NoCapability`, `NotAltScreen`, and `UnsafeStatus` (which are entirely invisible), `TooManyViewers` surfaces as an inline indicator to the user via the proto signal (see Story 2.5.1).

Files: `server/services/wsconn/connectrpc_websocket.go`

---

##### Task 1.1.1b: Add `too_many_viewers` field to `ScrollbackResponse` proto [XS]

Add `bool too_many_viewers = N;` (pick the next available field number in `ScrollbackResponse`) to `proto/session/v1/session.proto` with comment:

```proto
// too_many_viewers is true when ScrollGateTooManyViewers triggered a silent tmux fallback.
// The client uses this to show an inline ScrollLoadingPill-style notice that auto-clears on the
// next scroll response without this flag set.
bool too_many_viewers = N;
```

Run `make proto-gen` and confirm the generated Go files compile. The generated field `TooManyViewers bool` is what Task 1.1.1a sets in the response.

Files: `proto/session/v1/session.proto`

---

> **Ordering constraint (P1 risk control)**: Stories 1.1.1 and 1.1.2 MUST ship in the **same PR**. Do NOT split them into separate PRs — if the flag flip merges without the guard clause, every Claude session in normal-buffer mode (`NotAltScreen`), every busy session (`UnsafeStatus`), and every multi-tab viewer (`TooManyViewers`) shows a BLOCKED toast on upgrade. CI enforces this at the task level (TC-11 through TC-13 in validation.md must all pass before 1.1.2 can be called ready), but the structural protection is a single combined PR. If the reviewer insists on splitting, ship 1.1.1 first and merge it before opening 1.1.2.

---

#### Story 1.1.2: Flip flag to on-by-default

**As a** new Claude Code user, **I want** the scroll button to use PageUp/PageDown forwarding without changing any settings, **so that** I get Claude Code's native history paging immediately.

**Acceptance Criteria**:
- `FeatureAppScrollForwardingClaude` resolves to `true` for a fresh install with no persisted flag value.
  - *Given* `config.json` has no `feature_flags` entry for `terminal:app-scrollback-forwarding:claude`, *When* `scrollbackResultForRequest` reads the flag, *Then* `GetFeatureFlagWithDefault(flag, true)` returns `true`.
- An operator who persisted `false` before this change continues to get the tmux-native path.
  - *Given* `config.json` has `"feature_flags": {"terminal:app-scrollback-forwarding:claude": false}`, *When* the flag is read, *Then* it returns `false`.
- The `featureflags.Spec` description in `feature_flag_specs.go` says "Default: on" and mentions opt-out.

**Files**:
- `server/services/wsconn/connectrpc_websocket.go` (call site: `GetFeatureFlag` → `GetFeatureFlagWithDefault`)
- `server/services/feature_flag_specs.go` (Spec description update + `Default: true`)

##### Task 1.1.2a: Update call site and Spec [XS]

1. In `connectrpc_websocket.go` line ~3328, change:
   ```go
   config.LoadConfig().GetFeatureFlag(featureflags.TerminalAppScrollForwardingClaudeFlagName)
   ```
   to:
   ```go
   config.LoadConfig().GetFeatureFlagWithDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName, services.FeatureFlagDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName))
   ```
   This ensures the call site always uses the registry default (true), consistent with how `feature_flag_service.go:135` resolves every other flag.

2. In `feature_flag_specs.go` for `TerminalAppScrollForwardingClaudeFlagName`, add `Default: true` and update the description from "Default: off" to "Default: on after the scrollback-default-paging flip; persist `false` to opt back out."

Files: `server/services/wsconn/connectrpc_websocket.go`, `server/services/feature_flag_specs.go`

---

### Epic 1.2: Persist Scroll Mode in `config.json`

**Goal**: Add a `scroll_mode` field to `SessionDefaults` and wire it through the proto and service layer so the client can read and write it.

---

#### Story 1.2.1: Add `ScrollMode` field to config struct and proto

**As an** operator, **I want** to set `session_defaults.scroll_mode` in `config.json`, **so that** all users of this Stapler Squad instance start with my preferred scroll routing.

**Acceptance Criteria**:
- `config.SessionDefaults` has `ScrollMode string` with `json:"scroll_mode,omitempty"`.
  - *Given* a `config.json` with `"session_defaults": {"scroll_mode": "local"}`, *When* `config.LoadConfig().SessionDefaults.ScrollMode` is read, *Then* it returns `"local"`.
- `SessionDefaultsConfig` proto has `string scroll_mode = 16;` and `UpdateGlobalDefaultsRequest` has `string scroll_mode = 14;`.
- Generated proto Go code compiles (`make build`).

**Files**:
- `config/types.go` (add field to `SessionDefaults`)
- `proto/session/v1/session.proto` (add field 16 to `SessionDefaultsConfig`, field 14 to `UpdateGlobalDefaultsRequest`)

##### Task 1.2.1a: Config struct field [XS]

Add to `SessionDefaults` in `config/types.go` after the `Programs` field:

```go
// ScrollMode is the system-wide scroll routing preference: "auto" (default),
// "tui" (always app-forwarded PageUp/Down), or "local" (always tmux capture-pane).
ScrollMode string `json:"scroll_mode,omitempty"`
```

Files: `config/types.go`

##### Task 1.2.1b: Proto field additions [XS]

1. Add to `SessionDefaultsConfig`: `string scroll_mode = 16;` with a comment: "System-wide scroll routing preference: empty/'auto' (server default), 'tui' (always app-forwarded), or 'local' (always tmux capture-pane). Sent to the client to seed scrollSettings before first interaction."
2. Add to `UpdateGlobalDefaultsRequest`: `string scroll_mode = 14;` with a comment: "Empty string means 'clear the override / restore to auto'."
3. Run `make proto-gen` and confirm generated files in `gen/session/v1/` compile.

Files: `proto/session/v1/session.proto`

---

#### Story 1.2.2: Wire `scroll_mode` through `defaults_service.go`

**As a** client, **I want** `GetSessionDefaults` to return the configured `scroll_mode` and `UpdateGlobalDefaults` to persist it, **so that** the Settings UI can read and write the system-wide preference.

**Acceptance Criteria**:
- `GetSessionDefaults` response's `defaults.scroll_mode` equals `config.SessionDefaults.ScrollMode`.
  - *Given* `config.json` has `"session_defaults": {"scroll_mode": "local"}`, *When* `GetSessionDefaults` is called, *Then* `response.defaults.scroll_mode == "local"`.
- `UpdateGlobalDefaults` with `scroll_mode: "local"` persists `"local"` to `config.json` and echoes it in the response.
  - *Given* `scroll_mode` is unset, *When* `UpdateGlobalDefaults({scroll_mode: "local"})` is called, *Then* `config.SessionDefaults.ScrollMode == "local"` and the response `defaults.scroll_mode == "local"`.
- `UpdateGlobalDefaults` with `scroll_mode: ""` clears the field (restores `"auto"` behavior).

**Files**:
- `server/services/defaults_service.go` (`sessionDefaultsToProto` and `UpdateGlobalDefaults` handler)

##### Task 1.2.2a: `sessionDefaultsToProto` and `UpdateGlobalDefaults` [S]

1. In `sessionDefaultsToProto`, add:
   ```go
   ScrollMode: sd.ScrollMode,
   ```
   after the existing `AutonomousMaxTurns` assignment.

2. In `UpdateGlobalDefaults` handler (around line 146), add after the existing field assignments:
   ```go
   cfg.SessionDefaults.ScrollMode = req.Msg.ScrollMode
   ```

Files: `server/services/defaults_service.go`

---

## Phase 2: Frontend

### Epic 2.1: Seed `scrollSettings` from Server Config

**Goal**: After the page loads, `scrollSettings.getOverride()` reflects the server-configured `scroll_mode` when the user has not set an explicit localStorage preference.

---

#### Story 2.1.1: Add `setServerDefault` to `ScrollSettingsStore`

**As a** `scrollSettings` consumer, **I want** a `setServerDefault(value)` method on the store, **so that** the app-init hook can inject the server's preference without touching localStorage.

**Acceptance Criteria**:
- When `setServerDefault("local")` is called and `localStorage` has no explicit value, `getOverride()` returns `"local"`.
  - *Given* localStorage key `terminal-scroll-override` is absent, *When* `scrollSettings.setServerDefault("local")`, *Then* `scrollSettings.getOverride() === "local"`.
- When `localStorage` has `"tui"` explicitly set, `setServerDefault("local")` does not change `getOverride()`.
  - *Given* localStorage has `"tui"`, *When* `scrollSettings.setServerDefault("local")`, *Then* `scrollSettings.getOverride() === "tui"` (localStorage wins).
- When localStorage has `"auto"` explicitly set (user clicked "Auto-detect"), `setServerDefault("local")` does not change `getOverride()`.
  - *Given* localStorage has `"auto"`, *When* `scrollSettings.setServerDefault("local")`, *Then* `scrollSettings.getOverride() === "auto"` — a user's explicit "Auto-detect" choice is treated the same as any other explicit localStorage value.
- `setServerDefault("auto")` or `setServerDefault("")` is a no-op (code default is already `"auto"`).
- `subscribe` listeners fire after `setServerDefault` changes the effective override.

**Files**:
- `web-app/src/lib/terminal/scrollOverride.ts`

##### Task 2.1.1a: Extend `ScrollSettingsStore` interface and `createScrollSettings` [S]

1. Add `setServerDefault(value: ScrollOverride): void` to the `ScrollSettingsStore` interface.
2. In `createScrollSettings`, add a module-level `let serverDefault: ScrollOverride | null = null`.
3. Update `getOverride` to implement the layering: `memoryOverride` → explicit localStorage value (`"local"` or `"tui"`) → explicit localStorage `"auto"` → `serverDefault` → `DEFAULT_SCROLL_OVERRIDE`. The key rule: `serverDefault` wins only when the localStorage key is **absent** (returns `null`/`undefined`). A user who explicitly clicked "Auto-detect" and stored `"auto"` has made a deliberate choice — `setServerDefault` must not override it.

   Exact layering:
   ```ts
   const getOverride = (): ScrollOverride => {
     if (memoryOverride !== null) return memoryOverride;
     const stored = readRaw(SCROLL_OVERRIDE_KEY);
     // Explicit "local" or "tui" in localStorage always wins.
     if (stored === "local" || stored === "tui") return stored;
     // Explicit "auto" in localStorage: user deliberately chose auto; honour it without
     // letting serverDefault override it. Only fall through to serverDefault when the
     // key is absent entirely (stored === null/undefined).
     if (stored === "auto") return "auto";
     // localStorage key absent: server default wins over code default.
     return serverDefault ?? DEFAULT_SCROLL_OVERRIDE;
   };
   ```

4. Implement `setServerDefault(value)` to set `serverDefault`, then notify listeners if the effective override changed.

Files: `web-app/src/lib/terminal/scrollOverride.ts`

---

#### Story 2.1.2: `useServerScrollDefault` hook

**As a** React app, **I want** a hook that fetches the server-configured `scroll_mode` once and calls `setServerDefault`, **so that** every component reading `scrollSettings.getOverride()` gets the server value before first interaction.

**Acceptance Criteria**:
- On mount, the hook calls `GetSessionDefaults` and calls `scrollSettings.setServerDefault(response.defaults.scrollMode)`.
  - *Given* the server returns `scroll_mode: "local"`, *When* `useServerScrollDefault()` mounts, *Then* `scrollSettings.getOverride()` returns `"local"` (assuming no localStorage override).
- On RPC failure, the hook logs the error and leaves `scrollSettings.serverDefault` as `null` (falls through to `"auto"` code default).
- The fetch is debounced by a module-level `let fetched = false` guard so mounting the hook in multiple components fires only one RPC.

**Files**:
- `web-app/src/lib/hooks/useServerScrollDefault.ts` (new file)

##### Task 2.1.2a: Implement `useServerScrollDefault` [S]

```ts
"use client";
import { useEffect } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { scrollSettings } from "@/lib/terminal/scrollOverride";
import type { ScrollOverride } from "@/lib/terminal/scrollRouting";

let fetched = false;

function parseScrollMode(raw: string | undefined): ScrollOverride {
  return raw === "local" || raw === "tui" ? raw : "auto";
}

export function useServerScrollDefault(): void {
  useEffect(() => {
    if (fetched) return;
    fetched = true;
    const client = createClient(SessionService, getConnectTransport());
    client.getSessionDefaults({}).then((res) => {
      const mode = parseScrollMode(res.defaults?.scrollMode);
      scrollSettings.setServerDefault(mode);
    }).catch((err) => {
      console.error("useServerScrollDefault: failed to fetch scroll_mode:", err);
    });
  }, []);
}
```

Files: `web-app/src/lib/hooks/useServerScrollDefault.ts`

---

#### Story 2.1.3: Mount `useServerScrollDefault` in `RootShell`

**As a** user, **I want** the server scroll preference to be loaded before I interact with any terminal session, **so that** the first scroll correctly reflects the server-configured default.

**Acceptance Criteria**:
- `RootShell` calls `useServerScrollDefault()`.
  - *Given* the app loads with `scroll_mode: "local"` in config, *When* `RootShell` renders, *Then* `scrollSettings.getOverride()` resolves to `"local"` before the user opens a terminal.

**Files**:
- `web-app/src/app/RootShell.tsx`

##### Task 2.1.3a: Add hook call to `RootShell` [XS]

Import `useServerScrollDefault` and call it inside `RootShell`'s function body (before the return). No JSX changes needed — the hook is effect-only.

Files: `web-app/src/app/RootShell.tsx`

---

### Epic 2.2: Fix Wheel Handler Override Bypass

**Goal**: The mouse wheel scroll-up handler respects the user's `scrollOverride` before triggering a `ScrollbackRequest`, closing the logical hole where `override === "local"` still sends a forwarded PageUp.

---

#### Story 2.2.1: Check override before `triggerAltScreenScrollUp` in wheel handler and gesture-drag path

**As a** user who set `scrollOverride` to `"local"`, **I want** both mouse wheel-up and touch gesture-drag scroll-up in an alt-screen session to use tmux capture-pane, **so that** my explicit preference is honored consistently across all scroll input methods.

**Acceptance Criteria**:
- When `scrollOverride === "local"` and the terminal is in alt-screen mode, a wheel-up event does not call `triggerAltScreenScrollUp`.
  - *Given* `scrollOverride === "local"` and `altScreenActiveRef.current === true`, *When* a `WheelEvent` fires with `deltaY < 0`, *Then* `triggerAltScreenScrollUp` is not called (tmux fallback applies through the normal pager path).
- When `scrollOverride === "local"` and the terminal is in alt-screen mode, a touch gesture-drag scroll-up (`onAltScreenScrollUp` path) does not call `triggerAltScreenScrollUp`.
  - *Given* `scrollOverride === "local"` and `altScreenActiveRef.current === true`, *When* a touch gesture-drag triggers `onAltScreenScrollUp`, *Then* `triggerAltScreenScrollUp` is not called.
- When `scrollOverride === "auto"` or `"tui"`, the existing behavior is unchanged for both wheel and gesture-drag.

**Files**:
- `web-app/src/components/sessions/TerminalOutput.tsx`

##### Task 2.2.1a: Guard `triggerAltScreenScrollUp` with override check in both wheel and gesture-drag paths [XS]

**Wheel handler** (around line 1504–1508), change:
```ts
if (altScreenActiveRef.current && deltaY < 0) {
  triggerAltScreenScrollUp();
}
```
to:
```ts
if (altScreenActiveRef.current && deltaY < 0 && scrollOverride !== "local") {
  triggerAltScreenScrollUp();
}
```

**Gesture-drag / touch path** (`onAltScreenScrollUp` callback): apply the same guard. Find the `onAltScreenScrollUp` handler definition (the callback passed into the gesture-scroll hook) and add the same `scrollOverride !== "local"` guard before the `triggerAltScreenScrollUp()` call inside it.

The `scrollOverride` value is already in scope (read at line ~1093 via `useScrollSettings`). After adding the guard to the `useEffect` dependency array, verify no new ESLint exhaustive-deps warnings are introduced.

Files: `web-app/src/components/sessions/TerminalOutput.tsx`

---

### Epic 2.3: Scroll-Mode Settings UI

**Goal**: Users can set the system-wide scroll-mode preference from Settings > Appearance without editing `config.json` directly.

---

#### Story 2.3.1: Add `ScrollModeSetting` component to Settings > Appearance

**As a** user, **I want** a "Scroll Mode" radio group in Settings > Appearance that persists my preference to the server, **so that** my choice survives `localStorage` clears and applies on all browsers.

**Acceptance Criteria**:
- The Settings > Appearance page renders a 3-way radio group ("Auto-detect", "App history (page keys)", "Terminal history (tmux)") after `TerminalSettings`.
  - *Given* the Settings > Appearance page loads, *When* I see the scroll-mode section, *Then* all three options are visible with descriptive labels.
- Selecting "Terminal history (tmux)" calls `UpdateGlobalDefaults({scrollMode: "local"})` and immediately calls `scrollSettings.setOverride("local")` so routing updates in the current browser without a cold load.
  - *Given* "Auto-detect" is selected, *When* I select "Terminal history (tmux)", *Then* the RPC fires and `scrollSettings.getOverride()` returns `"local"`.
- The active option reflects the server-persisted value (fetched via `GetSessionDefaults` on mount).
- The option buttons are `<input type="radio">` within `<label>` elements (matching `InputModeSetting.tsx` exactly), providing native arrow-key keyboard navigation without custom handlers.
- Each option's description paragraph is linked via `aria-describedby` on its `<input>` element.
- A `role="status" aria-live="polite"` region announces "{label} selected" when the selection changes.
- If `updateGlobalDefaults` throws, `handleSelect` catches the error, reverts `current` to its previous value, and shows an inline error message. The UI does not remain `aria-busy` after a failure.

**Files**:
- `web-app/src/components/settings/ScrollModeSetting.tsx` (new file, reuse `InputModeSetting.css.ts` styles)
- `web-app/src/app/settings/page.tsx` (add `<ScrollModeSetting />` after `<TerminalSettings />`)
- `web-app/src/app/route-meta.ts` (verify settings page row exists; no change needed if already present)

##### Task 2.3.1a: `ScrollModeSetting` component [M]

Create `web-app/src/components/settings/ScrollModeSetting.tsx`:

```tsx
"use client";
// +feature: settings-scroll-mode
import { useState, useEffect, useCallback } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { scrollSettings } from "@/lib/terminal/scrollOverride";
import type { ScrollOverride } from "@/lib/terminal/scrollRouting";
import {
  container, sectionTitle, sectionDescription,
  optionRow, optionButton, optionButtonActive, optionLabel, optionDescription,
} from "./InputModeSetting.css";

const OPTIONS: { value: ScrollOverride; label: string; description: string }[] = [
  {
    value: "auto",
    label: "Auto-detect (recommended)",
    description: "Use page-key forwarding for Claude Code sessions in full-screen mode; tmux history otherwise.",
  },
  {
    value: "tui",
    label: "App history (page keys)",
    description: "Always forward PageUp/PageDown to the running program's own history navigation.",
  },
  {
    value: "local",
    label: "Terminal history (tmux)",
    description: "Always use tmux capture-pane scrollback, restoring the previous behavior.",
  },
];

export function ScrollModeSetting() {
  const [current, setCurrent] = useState<ScrollOverride>("auto");
  const [loading, setLoading] = useState(true);  // true until GetSessionDefaults resolves
  const [saving, setSaving] = useState(false);
  const [announcement, setAnnouncement] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const client = createClient(SessionService, getConnectTransport());
    client.getSessionDefaults({}).then((res) => {
      const mode = res.defaults?.scrollMode;
      if (mode === "local" || mode === "tui") setCurrent(mode);
      else setCurrent("auto");
    }).catch(() => {/* keep "auto" on error */}).finally(() => setLoading(false));
  }, []);

  const handleSelect = useCallback(async (value: ScrollOverride) => {
    const previous = current;
    setSaving(true);
    setError(null);
    try {
      const client = createClient(SessionService, getConnectTransport());
      await client.updateGlobalDefaults({ scrollMode: value === "auto" ? "" : value });
      scrollSettings.setOverride(value);
      setCurrent(value);
      const label = OPTIONS.find((o) => o.value === value)?.label ?? value;
      setAnnouncement(`${label} selected`);
    } catch {
      setCurrent(previous);
      setError("Failed to save scroll mode. Please try again.");
    } finally {
      setSaving(false);
    }
  }, [current]);

  return (
    <div className={container} aria-busy={saving}>
      <div>
        <h3 className={sectionTitle}>Scroll Mode</h3>
        <p className={sectionDescription}>
          Controls how the scroll toolbar button and mouse wheel page through history in terminal sessions.
        </p>
      </div>
      {error && <p role="alert" style={{ color: "var(--color-error)" }}>{error}</p>}
      <p className={sectionDescription} style={{ fontSize: "0.75rem", color: "var(--color-text-secondary)" }}>
        Saved to this browser. Use the scroll chip on mobile to override per session.
      </p>
      <div className={optionRow} role="radiogroup" aria-label="Scroll mode" aria-busy={loading}>
        {OPTIONS.map((opt) => {
          const isActive = current === opt.value;
          const descId = `scroll-mode-desc-${opt.value}`;
          return (
            <label
              key={opt.value}
              className={`${optionButton}${isActive ? ` ${optionButtonActive}` : ""}`}
            >
              <input
                type="radio"
                name="scroll-mode"
                value={opt.value}
                checked={isActive}
                onChange={() => handleSelect(opt.value)}
                disabled={saving || loading}
                aria-describedby={descId}
                data-testid={`scroll-mode-option-${opt.value}`}
              />
              <span className={optionLabel}>{opt.label}</span>
              <p id={descId} className={optionDescription}>{opt.description}</p>
            </label>
          );
        })}
      </div>
      <div
        role="status"
        aria-live="polite"
        aria-atomic="true"
        style={{ position: "absolute", width: 1, height: 1, overflow: "hidden" }}
      >
        {announcement}
      </div>
    </div>
  );
}
```

Files: `web-app/src/components/settings/ScrollModeSetting.tsx`

##### Task 2.3.1b: Wire into Settings page [XS]

In `web-app/src/app/settings/page.tsx`, import `ScrollModeSetting` and render `<ScrollModeSetting />` immediately after `<TerminalSettings />`.

After adding the new component file, run `make registry-generate` and commit the resulting changes to `docs/registry/features/` — the `// +feature: settings-scroll-mode` annotation in `ScrollModeSetting.tsx` triggers a registry entry that the CI "Check new RPCs have tests" gate requires. Missing this step causes a CI failure on `make registry-generate`.

Files: `web-app/src/app/settings/page.tsx`, `docs/registry/features/settings-scroll-mode.json` (generated)

---

##### Task 2.3.1c: Verify error handling in `handleSelect` [XS]

The `handleSelect` function's `catch` block must implement the following contract (all three points are required):

1. **Revert to last-known-good**: Store `const previous = current` before `setSaving(true)` and restore `setCurrent(previous)` in the `catch` block. The UI must not display the failed selection.
2. **Inline error message**: Maintain `const [error, setError] = useState<string | null>(null)`. Clear `error` at the start of each call (`setError(null)`). On catch, set it to `"Failed to save scroll mode. Please try again."`. Render as `<p role="alert">` above or below the radio group so screen readers announce it immediately.
3. **No indefinite busy state**: The `finally` block clears `saving` regardless of success or failure. The component must not remain `aria-busy={true}` after a catch.

No toast — the error is inline within the Settings panel. The existing `ScrollModeSetting.test.tsx` (Story 3.2.1) must include a test that mocks `updateGlobalDefaults` to reject and asserts that `current` reverts and the error paragraph is rendered.

Files: `web-app/src/components/settings/ScrollModeSetting.tsx`

---

### Epic 2.4: Discovery Banner

**Goal**: Existing users who upgrade are informed about the behavior change and offered a path to revert or learn more.

---

#### Story 2.4.1: `ScrollPagingUpgradeBanner` one-time info banner

**As an** existing user upgrading to this version, **I want** a brief, dismissible notice that scroll behavior changed, **so that** I understand why PageUp now navigates Claude Code's history instead of tmux scrollback.

**Acceptance Criteria**:
- A `SystemBanner` with `severity="info"` and the message "Scroll behavior updated: Claude Code sessions now use page-key forwarding. Go to Settings to restore the previous behavior." appears on first load after the upgrade.
  - *Given* `localStorage` key `scroll-paging-upgrade-dismissed` is absent and no explicit scroll override has been set, *When* the app loads, *Then* the banner is visible.
- Clicking "Got it" sets `scroll-paging-upgrade-dismissed=1` in localStorage and hides the banner permanently.
- Clicking "Go to Settings" navigates to `/settings` and also dismisses the banner.
- The banner does not appear if the user already has an explicit `scrollOverride` set (they consciously chose a mode; the upgrade change doesn't affect them).

**Files**:
- `web-app/src/components/system/ScrollPagingUpgradeBanner.tsx` (new file)
- `web-app/src/app/RootShell.tsx` (add `<ScrollPagingUpgradeBanner />` alongside `TmuxVersionMismatchBanner`)

##### Task 2.4.1a: `ScrollPagingUpgradeBanner` component [S]

Create `web-app/src/components/system/ScrollPagingUpgradeBanner.tsx`:

```tsx
"use client";
// +feature: ui:scroll-paging-upgrade-banner
import { useState } from "react";
import { SystemBanner } from "@/components/ui/SystemBanner";
import { SCROLL_OVERRIDE_KEY } from "@/lib/terminal/scrollOverride";
import { useRouter } from "@/lib/nav";

const DISMISSED_KEY = "scroll-paging-upgrade-dismissed";

function shouldShow(): boolean {
  if (typeof localStorage === "undefined") return false;
  if (localStorage.getItem(DISMISSED_KEY)) return false;
  // Don't nag users who already have any explicit override (including "auto" — that's a deliberate choice).
  const override = localStorage.getItem(SCROLL_OVERRIDE_KEY);
  if (override !== null) return false;
  return true;
}

export function ScrollPagingUpgradeBanner() {
  const [visible, setVisible] = useState(() => shouldShow());
  const router = useRouter();

  if (!visible) return null;

  const dismiss = () => {
    try { localStorage.setItem(DISMISSED_KEY, "1"); } catch { /* ok */ }
    setVisible(false);
  };

  return (
    <SystemBanner
      id="scroll-paging-upgrade"
      severity="info"
      icon="ℹ"
      testId="scroll-paging-upgrade-banner"
      message="Scroll behavior updated: Claude Code sessions now use page-key forwarding by default."
      actions={[
        {
          label: "Go to Settings",
          testId: "scroll-paging-upgrade-settings",
          onClick: () => { router.push("/settings"); dismiss(); },
        },
        {
          label: "Got it",
          testId: "scroll-paging-upgrade-dismiss",
          onClick: dismiss,
        },
      ]}
      onDismiss={dismiss}
    />
  );
}
```

Files: `web-app/src/components/system/ScrollPagingUpgradeBanner.tsx`

##### Task 2.4.1b: Mount in `RootShell` [XS]

Import `ScrollPagingUpgradeBanner` in `web-app/src/app/RootShell.tsx` and render it alongside `TmuxVersionMismatchBanner`.

Files: `web-app/src/app/RootShell.tsx`

---

### Epic 2.5: MULTIPLE_VIEWERS Inline Indicator

**Goal**: When a scroll is silently routed to tmux because multiple browsers have the session open, show a lightweight inline `ScrollLoadingPill`-style message in the scroll area so the user understands why PageUp did not forward to Claude Code's native history. This is distinct from and lighter-weight than the existing "BLOCKED toast" pattern — it is inline, non-blocking, and auto-clears.

---

#### Story 2.5.1: Show inline `ScrollLoadingPill` indicator for `tooManyViewers` scroll responses

**As a** user with two browsers open to the same session, **I want** a brief inline notice when scroll falls back to tmux history, **so that** I understand I'm viewing tmux scrollback instead of Claude Code's native history paging.

**Acceptance Criteria**:
- When a `ScrollbackResponse` with `tooManyViewers: true` is received, a `ScrollLoadingPill` (or equivalent inline element in the scroll area) is shown with the text "Viewing from multiple browsers — using terminal history instead."
  - *Given* two browser tabs have the same session open and a scroll-up fires, *When* the `ScrollbackResponse` arrives with `tooManyViewers: true`, *Then* the pill is visible in the scroll area.
- The pill auto-clears when the extra viewer disconnects and the next scroll response does not have `tooManyViewers: true`.
  - *Given* the second browser tab closes, *When* the next scroll-up fires and `ScrollbackResponse.tooManyViewers` is `false`, *Then* the pill is no longer visible.
- The indicator is an inline element (not a toast), does not block interaction, and disappears automatically without user dismissal.

**Files**:
- `web-app/src/components/sessions/TerminalOutput.tsx` (read `tooManyViewers` from `ScrollbackResponse` and conditionally render the pill)

**Depends on**: Task 1.1.1b (proto field `too_many_viewers`)

##### Task 2.5.1a: Wire `tooManyViewers` into scroll result display [S]

In the client component that processes `ScrollbackResponse` (likely `TerminalOutput.tsx` or the hook that calls `ScrollbackRequest`):

1. After receiving a `ScrollbackResponse`, read `response.tooManyViewers` (the generated proto field from Story 1.1.1b).
2. Maintain a state variable `showMultiViewerPill: boolean` initialized to `false`.
3. Set `showMultiViewerPill = response.tooManyViewers ?? false` after each scroll response.
4. Render a `ScrollLoadingPill` (or inline `<div>` matching `ScrollLoadingPill.tsx`'s styles) with the text "Viewing from multiple browsers — using terminal history instead." when `showMultiViewerPill` is `true`. The pill sits inside the scroll area, not in a toast/overlay layer.
5. When `showMultiViewerPill` becomes `false` (next scroll response without the flag), the pill disappears — no manual dismiss required.

Files: `web-app/src/components/sessions/TerminalOutput.tsx`

---

## Phase 3: Tests and Verification

### Epic 3.1: Go Tests

---

#### Story 3.1.1: Update and extend config and scrollback tests

**Acceptance Criteria**:
- `TestConfig_GetFeatureFlag_should_ReturnFalse_When_AppScrollForwardingClaudeFlagNotSet` is updated (or complemented) to match the new behavior: an unset flag returns `true` (the new default) via `GetFeatureFlagWithDefault`.
  - *Given* `GetFeatureFlagWithDefault(FeatureAppScrollForwardingClaude, true)` is called with no persisted value, *Then* it returns `true`.
- A new test verifies the `TooManyViewers` guard: a `scrollbackResultForRequest` call with `subscriberCount == 2` and the flag on falls through to the tmux fallback, never calling `ForwardScroll`.
- A new test verifies the `NotAltScreen` guard: a `scrollbackResultForRequest` call with `altScreen == false` and the flag on falls through to the tmux fallback, never calling `ForwardScroll`. This is the AC-4 regression test for "normal-buffer sessions are unaffected."
- A new test verifies the `UnsafeStatus` guard: a `scrollbackResultForRequest` call with a busy session status and the flag on falls through to the tmux fallback, never calling `ForwardScroll`.
- A new test verifies `sessionDefaultsToProto` maps `config.SessionDefaults.ScrollMode` to proto `ScrollMode`.
- `make test ./config/... ./server/services/wsconn/... ./server/services/...` passes.

**Files**:
- `config/config_test.go`
- `server/services/wsconn/scrollback_response_test.go` (or `connectrpc_websocket_test.go`)
- `server/services/defaults_service_test.go` (or new `defaults_service_scroll_test.go`)

##### Task 3.1.1a: Update existing + add new Go tests [M]

1. In `config/config_test.go` around line 1340, rename or complement `TestConfig_GetFeatureFlag_should_ReturnFalse_When_AppScrollForwardingClaudeFlagNotSet` with a table-driven test that verifies both cases: absent flag + `GetFeatureFlagWithDefault(flag, true)` → `true`; absent flag + `GetFeatureFlag(flag)` → `false` (unchanged behavior of the old function).

2. In `server/services/wsconn/scrollback_response_test.go`, add a table-driven test `TestScrollbackResultForRequest_SilentFallbackCases` covering all three silent-fallback gate failures:
   - `subscriberCount == 2` → `ScrollGateTooManyViewers` → `ScrollbackResult.AppScroll == nil`
   - `altScreen == false` → `ScrollGateNotAltScreen` → `ScrollbackResult.AppScroll == nil`
   - busy session status → `ScrollGateUnsafeStatus` → `ScrollbackResult.AppScroll == nil`

   Each case should have the flag set to `true` and assert the returned result uses the tmux-native path, not `ForwardScroll`.

3. In `server/services/defaults_service_test.go`, add `TestSessionDefaultsToProto_ScrollMode` asserting `sessionDefaultsToProto(cfg).ScrollMode == cfg.SessionDefaults.ScrollMode` for a non-empty value.

Files: `config/config_test.go`, `server/services/wsconn/scrollback_response_test.go`, `server/services/defaults_service_test.go`

---

### Epic 3.2: TypeScript Tests

---

#### Story 3.2.1: Unit tests for `scrollOverride.ts` changes and `ScrollModeSetting`

**Acceptance Criteria**:
- `scrollOverride.ts` tests cover `setServerDefault` layering: server default wins over code default when localStorage is absent; localStorage explicit value (`"local"` or `"tui"`) wins over server default; localStorage explicit `"auto"` wins over server default (user deliberately chose auto); `setServerDefault("auto")` leaves code default active.
- `ScrollModeSetting` test: renders three options, clicking "Terminal history (tmux)" fires `updateGlobalDefaults` mock and sets `scroll-mode-option-local` as `aria-checked=true`.
- `bun run test -- --testPathPattern="scrollOverride|ScrollModeSetting"` passes (no coverage flag to keep it fast).

**Files**:
- `web-app/src/lib/terminal/scrollOverride.test.ts` (extend existing or create if absent)
- `web-app/src/components/settings/ScrollModeSetting.test.tsx` (new file)

##### Task 3.2.1a: `scrollOverride.ts` unit tests [S]

Extend (or create) `scrollOverride.test.ts` with four new cases covering `setServerDefault` layering: (a) absent localStorage + server default → server default wins; (b) explicit `"tui"` in localStorage + server default `"local"` → `"tui"` wins; (c) explicit `"auto"` in localStorage + server default `"local"` → `"auto"` wins (user's deliberate choice respected); (d) `setServerDefault("auto")` with absent localStorage → resolves to `DEFAULT_SCROLL_OVERRIDE`.

Files: `web-app/src/lib/terminal/scrollOverride.test.ts`

##### Task 3.2.1b: `ScrollModeSetting` component test [S]

Create `ScrollModeSetting.test.tsx` following `InputModeSetting.test.tsx` as a template: mock `SessionService.getSessionDefaults` to return `{scrollMode: "local"}`, render `<ScrollModeSetting />`, assert the "local" button is `aria-checked=true`.

Files: `web-app/src/components/settings/ScrollModeSetting.test.tsx`

---

### Epic 3.3: CI Gate

---

#### Story 3.3.1: `make quick-check` passes

**Acceptance Criteria**:
- `make quick-check` (build + test + lint) passes with zero failures.
  - *Given* all Phase 1 and Phase 2 changes are committed, *When* `make quick-check` runs, *Then* exit code is 0.
- `make gazelle` produces no diff (no new Go imports that need BUILD.bazel updates).

**Files**: none (validation only)

##### Task 3.3.1a: Run `make quick-check` and fix any issues [S]

1. `make proto-gen` (after proto changes from Story 1.2.1b).
2. `make gazelle` (after any new Go imports).
3. `make quick-check`.
4. Fix any lint/vet/test failures before marking this story done.

---

## Effort Estimate

| Phase / Epic | Tasks | Size | Notes |
|---|---|---|---|
| 1.1 — Flag flip + multi-tab guard + proto signal | 3 | XS + XS + XS | 3 files, ~15 LOC; proto regen required for `too_many_viewers` |
| 1.2 — Config struct + proto + service | 3 | XS + XS + S | 3 files, proto regen required |
| 2.1 — Store seeding (setServerDefault + hook + mount) | 3 | S + S + XS | 2 new files + 1 edit |
| 2.2 — Wheel handler fix | 1 | XS | 1 line in TerminalOutput.tsx |
| 2.3 — Settings UI (radio inputs, aria, error state) | 3 | M + XS + XS | 1 new component + 1 edit; `<input type="radio">` pattern, `aria-describedby`, live-region, error handling |
| 2.4 — Discovery banner | 2 | S + XS | 1 new component + 1 edit |
| 2.5 — MULTIPLE_VIEWERS inline indicator | 1 | S | 1 file edit; depends on Task 1.1.1b proto field |
| 3.1 — Go tests | 1 | M | 3 test files |
| 3.2 — TypeScript tests | 2 | S + S | 2 test files; `ScrollModeSetting.test.tsx` must cover error-revert case |
| 3.3 — CI gate | 1 | S | Blocking check |
| **Total** | **20 tasks** | | **~10 files modified, ~6 files created** |

Recommended agent execution order: Phase 1 (can run as one agent), then Phase 2 stories 2.1–2.5 (independent; can parallelize 2.1+2.2+2.4 as one wave, 2.3+2.5 as another after 1.1.1b lands), then Phase 3.

<!-- Reference definitions for task-size markers used throughout this document as notation, not as hyperlinks -->
[XS]: #
[S]: #
[M]: #
