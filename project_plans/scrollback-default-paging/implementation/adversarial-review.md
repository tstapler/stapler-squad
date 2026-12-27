# Adversarial Review: scrollback-default-paging
**Date**: 2026-11-19
**Verdict**: BLOCKED

---

## Blockers

- [ ] **`ScrollGateNotAltScreen` missing from Story 1.1.1's silent-fallback guard** — After the flag flip, any Claude session that is currently in normal-buffer mode (Claude exited its TUI, session at a bash prompt inside the Claude process, or Claude hasn't yet entered alt-screen) will receive a BLOCKED `AppScrollbackResponse` instead of the previous silent tmux capture-pane fallback. This directly violates AC-4: "Sessions that do not pass `AppScrollGate` (non-Claude programs, **normal-buffer sessions**) are unaffected." `ScrollGateNotAltScreen` is the normal-buffer session case. `features.md` §5 edge-cases table explicitly shows `ScrollGateNotAltScreen` with flag on → BLOCKED, and §5 prose calls it "the largest practical risk for 'make on by default.'" Task 1.1.1a adds `TooManyViewers` to the guard clause but leaves `NotAltScreen` exposed. **Fix**: add `ScrollGateNotAltScreen` to the guard alongside `TooManyViewers`:
  ```go
  gateFailure != instance.ScrollGateNoCapability &&
  gateFailure != instance.ScrollGateTooManyViewers &&
  gateFailure != instance.ScrollGateNotAltScreen
  ```
  Add a corresponding test `TestScrollbackResultForRequest_NotAltScreen_SilentFallback` in Story 3.1.1.

---

## Concerns (non-blocking)

- [ ] **1.1.1 → 1.1.2 ordering gap in the dependency diagram** — The dependency visualization shows Stories 1.1.1 and 1.1.2 as parallel (both feeding the same junction to Phase 2), not sequential. The agent-execution note says "Phase 1 (can run as one agent)" which preserves order implicitly, but nothing prevents a future developer or automated dispatcher from cherry-picking 1.1.2 alone into a separate PR and shipping the flag flip before the guard. `pitfalls.md` §1 rates the multi-tab regression "High Severity / visible regression." — Add an explicit "1.1.1 → 1.1.2 (ordered; must not ship separately)" annotation to the dependency diagram, or merge the two tasks into a single commit.

- [ ] **`localStorage` `"auto"` treated as "unset" violates the stated layering contract** — `getOverride` in Task 2.1.1a treats any stored value other than `"local"` or `"tui"` as `null`, falling through to `serverDefault`. A user who explicitly clicked "Auto-detect" via the in-terminal toolbar (which persists `"auto"` in localStorage) would have that choice silently overridden if an operator later sets `config.json` `scroll_mode: "local"`. The plan's own design contract says "localStorage explicit override > server config," but `"auto"` stored in localStorage is indistinguishable from "not set" under the proposed code. — Change `parsed` to treat `"auto"` as an explicit stored value: `const parsed = stored === "local" || stored === "tui" || stored === "auto" ? stored : null;`. The Settings UI's "Auto" button should correspondingly write `"auto"` to localStorage (via `setOverride`) to record the explicit intent, in addition to clearing the server config.

- [ ] **Pitfall #2 (busy-session wrong toast copy) not addressed** — `pitfalls.md` §2 rates this "Medium Severity": when `AppScrollGate` returns `ScrollGateUnsafeStatus` (Claude is Executing, NeedsApproval, etc.), `mapGateReason` maps it to `SCROLL_BLOCKED_REASON_UNSPECIFIED`, which the client's `blockedToastCopy` renders as "another viewer is connected" — factually wrong when the real cause is a busy session. The flag flip makes this toast visible for the first time (previously the flag was off). The plan's tech-debt disposition table does not list this, and no story addresses it. — Either add a `SCROLL_BLOCKED_REASON_UNSAFE_STATUS` proto enum value and distinct copy (e.g. "Claude is busy right now — try again when it's idle"), or add `ScrollGateUnsafeStatus` to the silent fallback guard (treating a busy Claude session like `NotAltScreen` — user gets tmux history instead of a confusing toast).

- [ ] **Story 2.2.1 fixes wheel-up but leaves gesture-drag bypass unaddressed** — `pitfalls.md` §5 identifies two override-bypass paths: the wheel handler (`deltaY < 0` check at line 1504) **and** gesture-drag touch events routed through `onAltScreenScrollUp`, which also calls `triggerAltScreenScrollUp` directly without reading `scrollOverride`. Task 2.2.1a only patches the wheel-handler path. A user with `scrollOverride === "local"` who drag-scrolls on a touch device would still fire a `ScrollbackRequest` RPC (and after the flag flip, get a forwarded PageUp). — Extend the Story 2.2.1 fix to also guard the `onAltScreenScrollUp` / gesture-drag path with the same `scrollOverride !== "local"` check, and add a test case for the drag path.

---

## Minor

- `useServerScrollDefault` has no test story and its module-level `let fetched = false` makes it untestable without full module reload (Jest module isolation). The `fetched = true` guard is set before the fetch resolves, so a first-load network failure permanently suppresses the hook for that browser session (no retry until page reload). Consider setting `fetched = true` only on success, or exporting a `resetFetchedForTest` guard. Add a test to Story 3.2.1.

- `ScrollPagingUpgradeBanner` has no test story. Story 3.2.1 covers only `scrollOverride.ts` and `ScrollModeSetting`. The banner's conditional-show logic (`shouldShow()`) and dismiss-on-navigate flow are untested. Add `ScrollPagingUpgradeBanner.test.tsx` to Story 3.2.1.

- `SCROLL_OVERRIDE_KEY` is referenced via `import { SCROLL_OVERRIDE_KEY } from "@/lib/terminal/scrollOverride"` in `ScrollPagingUpgradeBanner`. No task explicitly exports this constant. If it is currently module-private, the import fails at build time. Task 2.4.1a should include an `export` qualifier on the constant or confirm it is already exported.

- Flag constant reference inconsistency: `requirements.md` code map cites `config.FeatureAppScrollForwardingClaude` in `config/config.go`; plan tasks use `featureflags.TerminalAppScrollForwardingClaudeFlagName`. The plan should confirm these resolve to the same string `"terminal:app-scrollback-forwarding:claude"` and use a single reference throughout to avoid an implementer reaching for the wrong package.

- `ScrollGateNoActiveController` (controller not yet started at session creation) is unaddressed. It is a Claude session that may still be in normal-buffer mode while claudectl is initialising. It will BLOCKED after the flag flip rather than falling back to tmux. This case is narrower than `NotAltScreen` (controller always starts within seconds) but worth noting — if added to the silent fallback guard alongside `NotAltScreen` and `TooManyViewers`, it eliminates the entire startup-window toast class.

---

## Re-Review Pass 1 (2026-11-19)
**Verdict**: RESOLVED

The previously-blocked item — `ScrollGateNotAltScreen` missing from Story 1.1.1's silent-fallback guard — is now fixed in the plan.

**Check 1 — Guard clause (Task 1.1.1a, plan lines 162–163):** The guard condition now explicitly includes `ScrollGateNotAltScreen` alongside `TooManyViewers` and `UnsafeStatus`:
```go
gateFailure != instance.ScrollGateNoCapability &&
gateFailure != instance.ScrollGateTooManyViewers &&
gateFailure != instance.ScrollGateNotAltScreen &&
gateFailure != instance.ScrollGateUnsafeStatus
```
Story 1.1.1 also has a dedicated AC bullet for the `NotAltScreen` case (lines 139–142) calling out the normal-buffer session scenario and tying it to AC-4.

**Check 2 — Test coverage (Story 3.1.1, Task 3.1.1a):** Story 3.1.1 explicitly names a `NotAltScreen` test case: "`altScreen == false` → `ScrollGateNotAltScreen` → `ScrollbackResult.AppScroll == nil`" as one of three rows in the `TestScrollbackResultForRequest_SilentFallbackCases` table-driven test. The story's AC also states "A new test verifies the `NotAltScreen` guard... This is the AC-4 regression test for 'normal-buffer sessions are unaffected.'"

Both requirements are satisfied. The blocker is resolved.
