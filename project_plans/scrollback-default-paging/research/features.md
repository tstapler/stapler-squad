# Scrollback Default Paging — Feature Landscape Research

## 1. AppScrollGate — What It Checks

**File:** `session/instance/scroll_gate.go` — `AppScrollGate(inst *Instance, subscriberCount int)`

Four sequential checks, all must pass:

1. **Adapter coverage** — `resolveScrollAdapter(inst.GetProgram()) != nil`. Today only `ClaudeScrollAdapter` is registered; any non-Claude program (agy, pi, shell) returns `ScrollGateNoCapability` and falls straight through to tmux-native without an `AppScrollbackResponse`.

2. **Alt-screen active** — `inst.GetAltScreenActive()`. Claude Code's fullscreen conversation UI runs in the alternate screen buffer; a bare shell tab or a session that hasn't loaded Claude yet is not in alt-screen and fails here (`ScrollGateNotAltScreen`).

3. **Status controller active + idle-equivalent** — reads `inst.GetDetectedStatusInfo()` (controllerActive bool + DetectedStatus). Two distinct failure modes:
   - `ScrollGateNoActiveController` — no claudectl/PiStatusSource registered at all (session just created, controller startup not finished).
   - `ScrollGateUnsafeStatus` — controller active but status is `Executing`, `NeedsApproval`, `Processing`, `InputRequired`, `Error`, `TestsFailing`, `WaitingForAgent`, or `Compacting`. Safe statuses: `StatusIdle`, `StatusReady`, `StatusSuccess`; and `StatusUnknown` is also allowed _only_ when a controller is active (to avoid confusing "unknown because no controller" with "unknown because MatchLines didn't match").

4. **Exactly one subscriber** — `subscriberCount == 1`. Two distinct failure modes:
   - `subscriberCount < 0` (the `PathLegacyPerConnection` sentinel) → `ScrollGateUnsupportedPath`.
   - `subscriberCount > 1` → `ScrollGateTooManyViewers`.

The gate does **not** consult the feature flag; the flag check is an outer layer in `scrollbackResultForRequest` (wsconn).

## 2. Gate Failure — Does It Fall Back Silently?

**File:** `server/services/wsconn/connectrpc_websocket.go`, `scrollbackResultForRequest` (~line 3307)

```go
if p.writer != nil && config.LoadConfig().GetFeatureFlag(featureflags.TerminalAppScrollForwardingClaudeFlagName) {
    if _, gateFailure, _ := instance.AppScrollGate(p.instance, p.subscriberCount); gateFailure != instance.ScrollGateNoCapability {
        ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
        outcome, blockedReason, content, ferr := p.instance.ForwardScroll(ctx, p.subscriberCount, p.hub)
        cancel()
        if ferr != nil {
            log.Error(...) // logs error, falls through to tmux-native
        } else {
            return ScrollbackResult{AppScroll: &AppScrollResult{...}}, nil
        }
    }
}
// tmux-native fallback
content, err := p.fallback(p.startLine, p.endLine)
return ScrollbackResult{Content: content}, err
```

The flag is off by default (`GetFeatureFlag` → false for absent key), so today **every scrollback request goes straight to tmux-native** regardless of AppScrollGate's verdict.

When the flag is on:
- If `gateFailure == ScrollGateNoCapability` (non-Claude program) → still falls through to tmux-native silently.
- For every other gate failure → `ForwardScroll` is called anyway (so it can produce a typed `BLOCKED` outcome+reason for the client UI to display, e.g. "multiple viewers" toast). No tmux-native fallback for those cases at the ForwardScroll layer.
- If `ForwardScroll` returns a non-nil error (e.g. SendInputViaControlMode fails, resize race during capture) → **logs the error and falls back to tmux-native silently**.
- For read-only attaches (`p.writer == nil`) → skips ForwardScroll, falls straight to tmux-native.

Summary: flag-off = always tmux-native. Flag-on + non-Claude = tmux-native (silent). Flag-on + Claude + gate fails = typed BLOCKED response. Flag-on + Claude + gate passes + ForwardScroll error = tmux-native (error logged).

## 3. ForwardScroll — Mechanism

**File:** `session/instance/instance_scroll_forward.go`

Flow: `scrollForwardGateOutcome` → `scrollLease.tryAcquire()` → `hub.BeginScrollForward()` (attach-barrier) → `resolveScrollAdapter` → `adapter.KeySequences(ScrollUp)` → `SendInputViaControlMode(seq)` → `captureForwardedScroll`.

**Key injection:** Sends `\x1b[5~` (xterm PageUp, ESC [ 5 ~) via `SendInputViaControlMode`. Claude Code's fullscreen conversation view responds by scrolling up one page. This was confirmed in the Story 1.2.1 live spike.

**Capture:** `ClaudeScrollAdapter` uses `RedrawQuiescenceCapture` (not `NativeScrollbackDelegateCapture`). After sending the key, `captureViaRedrawQuiescence` polls `CapturePaneContentPriority` every 150 ms until the pane output stops changing (max 2 s), then compares the captured bytes against the lease's `lastCaptured` to determine `DELIVERED` vs `AT_TOP`. A concurrent resize during the capture window causes `errScrollForwardResizeRaced` → caller falls back to tmux-native.

Return values: `(outcome ScrollForwardOutcome, blockedReason ScrollBlockedReason, content []byte, err error)`. On gate failure, returns `BLOCKED` with a typed `ScrollBlockedReason` and no error; on hard errors, returns a non-nil `err`.

## 4. Other Programs — agy, pi, Gemini

**Files:** `session/instance/instance_tmux.go`, `session/instance/scroll_adapter.go`

`resolveScrollAdapter` only registers `ClaudeScrollAdapter`:
```go
func resolveScrollAdapter(program string) ScrollAdapter {
    if claude := NewClaudeScrollAdapter(); claude.CanHandle(program) {
        return claude
    }
    return nil
}
```

There are no `AgyScrollAdapter` or `PiScrollAdapter` types in the codebase. The feature flag is deliberately scoped per-adapter: `FeatureAppScrollForwardingClaude = "terminal:app-scrollback-forwarding:claude"` with comments noting future `:pi` and `:agy` keys would be separate flags. So extending to agy/pi requires:
- Adding `IsAgy`/`IsPi`-based `ScrollAdapter` implementations (key sequences TBD for each program).
- Adding them to `resolveScrollAdapter`.
- Adding separate feature flag constants.

The `IsClaude`, `IsPi`, and `isAgy` helpers all use the same pattern: resolve custom program config, then check each whitespace-delimited token's `filepath.Base`. `IsClaude` matches basename `"claude"` exactly; `IsPi` matches `"pi"` exactly; `isAgy` uses a substring match for `"agy"` or `"antigravity"`.

## 5. Edge Cases

| Scenario | AppScrollGate verdict | Behavior |
|---|---|---|
| Multi-viewer session (2+ WebSocket connections) | `ScrollGateTooManyViewers` → BLOCKED | Typed BLOCKED response to client; no key injection |
| Session starts but Claude hasn't launched yet (no alt-screen) | `ScrollGateNotAltScreen` | With flag on: BLOCKED. With flag off: tmux-native |
| Claude busy (Executing / NeedsApproval) | `ScrollGateUnsafeStatus` | With flag on: BLOCKED. Prevents key injection mid-execution |
| Read-only attach (viewer, not writer) | `p.writer == nil` check in wsconn | Skips ForwardScroll entirely; tmux-native even with flag on |
| Pane resize during capture | `errScrollForwardResizeRaced` from ForwardScroll | Falls back to tmux-native (error logged) |
| PathLegacyPerConnection (`subscriberCount < 0`) | `ScrollGateUnsupportedPath` | BLOCKED response (not tmux-native fallback) — per design/ux.md Surface 3 |
| ForwardScroll lease contention (second concurrent scroll request) | `BLOCKED / LEASE_CONTENTION` from scrollLease | Returns BLOCKED with no error |
| `StatusUnknown` with no active controller | `ScrollGateNoActiveController` | BLOCKED (StatusUnknown without a controller is not treated as safe) |
| `StatusUnknown` with controller active (MatchLines catch-all) | Passes check (3) | Gate passes; scroll proceeds |

The largest practical risk for "make on by default": sessions where the **status controller hasn't started yet** or where **Claude Code hasn't entered alt-screen** will BLOCK rather than gracefully fall through. Users who scroll before Claude Code launches its TUI would see a BLOCKED toast instead of tmux scrollback. This is the main design tension the feature needs to resolve.

## 6. Existing Test Coverage

**scroll_gate_test.go** — 11 `TestAppScrollGate_*` tests covering: all-pass, `StatusUnknown` with/without controller, `StatusSuccess`, `StatusReady`, `StatusExecuting`, `StatusNeedsApproval`, no active controller, too-many-viewers (subscriberCount=2), legacy path (-1 sentinel), not-alt-screen. Good orthogonal coverage of every `ScrollGateFailure` variant.

**instance_scroll_forward_test.go** — 11 `TestForwardScroll_*` tests covering: happy-path DELIVERED, BLOCKED on multiple viewers, distinct BLOCKED reasons for -1 vs >1 subscriber, lease contention, release on SendInputViaControlMode error, release on capture error, observability (metrics/log) on DELIVERED/AT_TOP/BLOCKED/error paths. No test for the flag-off short-circuit at the wsconn layer (that is covered by `feature_flag_service_ws_test.go` and `connectrpc_websocket_test.go`).

**connectrpc_websocket_test.go** (line 3641) and **terminal_readonly_ws_test.go** (line 198) — integration-level tests that set `TerminalAppScrollForwardingClaudeFlagName = true` to exercise the full ws → ForwardScroll path.

**scroll_adapter_test.go** — Covers `resolveScrollAdapter` returning `ClaudeScrollAdapter` for Claude programs and nil for non-Claude programs; regression test for the `isClaudeAntigravityFamily-vs-AgyAdapter.CanHandle` class of drift.
