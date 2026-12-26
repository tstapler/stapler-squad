# Implementation Plan: fix-stuck-connecting-overlay

**Feature**: Suppress the persistent "Connecting…" overlay for background (inactive) keep-alive windows where hidden DOM prevents ResizeObserver from firing.
**Date**: 2026-11-30
**Status**: Ready for implementation
**ADRs**: None

---

## Domain Glossary

| Term | Definition | Notes |
|------|-----------|-------|
| `active` | Whether the window that owns a `ConnectingPlaceholder` is the currently-focused window | Boolean prop passed from `WindowKeepAliveHost` through `renderConnecting` |
| `ConnectingPlaceholder` | Full-pane opaque overlay component rendered per-window to show connection progress for sessions in that window | Renders "Connecting {title}..." per pending session; located at `web-app/src/components/window/ConnectingPlaceholder.tsx` |
| `TerminalConnectionStatus` | Tri-state enum `"connecting" \| "connected" \| "failed"` published by `TerminalOutput` to the global `terminalConnectionStatus` store | Absent entries default to `"connecting"` |
| `terminalConnectionStatus` store | Module-level `Map<sessionId, {status, retry}>` subscribed to via `useSyncExternalStore` | Located at `web-app/src/lib/terminal/terminalConnectionStatus.ts` |
| `isWaitingForStableSize` | React state inside `TerminalOutput`; true until `ResizeObserver` fires a valid non-zero size | Blocks `connect()` from being called |
| `warmRef` | Ref inside `usePooledTerminal`; true if the terminal pool entry has been connected before | Determines initial `isLoadingInitialContent` value |
| `isLoadingInitialContent` | React state inside `TerminalOutput`; true until first terminal output frame arrives or connection is established | Contributes to `connectionStatus` calculation |
| `windowActive` | Prop on `TerminalOutput`; false for background keep-alive windows | Already threaded in; not currently used to gate overlay |
| `ConnectingItem` | Interface `{ id, title, status }` representing one session's connection state for display in `ConnectingPlaceholder` | Defined in `useConnectingAnnouncements.ts` |

---

## Approaches Considered (Creative Pass)

Three distinct high-level approaches were evaluated before selecting the plan:

**Approach A — Suppress overlay for inactive windows (chosen)**
One-line guard `if (!active) return null` in `ConnectingPlaceholder`, mirroring the identical guard in `useConnectingAnnouncements`.
- Strength: Zero change to connection semantics; matches existing codebase pattern exactly.
- Weakness: Background sessions still attempt connection (minor resource usage for sessions never visited by user).

**Approach B — Defer connection until window activates**
Gate `useTerminalSizing`'s `connect()` call behind `windowActive=true`. Background sessions never connect until focused.
- Strength: Saves server resources for sessions the user never visits.
- Weakness: Medium complexity; changes when streams are established; may break background session monitoring.

**Approach C — Inject synthetic size for hidden panes**
When `windowActive=false` and `containerWidth=0`, inject cached dimensions to allow `connect()` to proceed, so the terminal connects silently and clears its own status.
- Strength: Background sessions connect silently; status clears naturally without overlay change.
- Weakness: Requires cached dimensions; more complex; allows hidden-pane connections that consume server bandwidth.

**Decision**: Approach A. It is the minimum-risk fix, correct behavior (overlay is a cosmetic layer, not a connection gate), and follows the established `useConnectingAnnouncements` pattern already present in the same feature area.

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|-----------|---------------|--------|---------------------|--------|
| `ConnectingPlaceholder` active guard | Conditional render on prop (pure function of `active`) | React idioms | Debounced timer / timeout | A pure prop-driven guard avoids timing edge cases when window switches rapidly |
| `ConnectingPlaceholder` render | Early return (`if (!active) return null`) | Existing `useConnectingAnnouncements` | CSS `visibility:hidden` | Early return avoids running `useTerminalConnectionStatuses` unnecessarily; CSS hide still runs the hook |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|------|----------------|--------------|----------------|
| `ConnectingPlaceholder.tsx` / `terminalConnectionStatus.ts` | None — focused, single-responsibility components | Extend as-is | No SOLID/DDD violations in the touched area; the fix does not add new instances of any existing pattern problem |

---

## Migration Plan

N/A — no schema or data changes.

---

## Observability Plan

- **Logs**: No new log lines needed. The existing `[TerminalOutput]` console logs capture size-stability and connection lifecycle.
- **Metrics**: No new metrics. This is a rendering fix with no server-side change.
- **Alerts**: No new alerts required.

---

## Risk Control

- **Feature flag**: Not gated — the fix is a purely cosmetic rendering guard with no behavioral impact on connected sessions.
- **Rollback procedure**: Standard revert via PR close + revert commit.
- **Staged rollout**: Full rollout on merge.

---

## Unresolved Questions

None.

---

## Cross-Artifact Consistency Notes (Phase 4 findings, resolved inline)

**AC 2 coverage** (consistency review flagged as BLOCKER — resolved): AC 2 requires "connected state or a clear error/retry UI" on window switch. This is covered by preserving existing behavior: `TerminalOutput` already drives the connection lifecycle (connecting → connected or failed), and `ConnectingPlaceholder` already renders the failed state with "Could not connect to {title}" + `RetryButton`. No new story is needed; the fix does not change this lifecycle.

**AC 3 mobile coverage** (consistency review flagged as BLOCKER — resolved): AC 3 (mobile remote access, sibling windows) is covered by Story 1.1.2 Task 1.1.2a, which explicitly requires "Manual smoke test on mobile remote access (`:8444`)". No additional story is needed.

**ARIA for inactive windows** (consistency review flagged as BLOCKER — resolved): The plan places `useConnectingAnnouncements` before the early-return guard (required by React hooks rules). This is not a contradiction with UX AC 5 ("no announcements for background windows") because `useConnectingAnnouncements` already has its own internal `if (!active) return;` guard. ARIA announcements are suppressed by the hook itself when `active=false`. Confirmed in `useConnectingAnnouncements.ts` per the research phase.

---

## Pre-mortem P1 Risk Mitigations (Phase 4 findings)

**P1 — Cold-connect delay on window switch (> 3 s on mobile)**: Background sessions deferred by ResizeObserver blocking will begin connecting when the user focuses their window (triggering `ResizeObserver` on the now-visible DOM). Sub-3 s is aspirational; the fix reduces user-visible annoyance (no stuck overlay on background windows) but does not guarantee sub-3 s reconnection on mobile. If sub-3 s is a hard requirement, Approach B (defer connection until window activates) would be the correct solution, but it carries higher complexity and scope. This plan accepts the risk and limits scope to the overlay suppression.

**P1 — `active` guard is window-scoped, not session-scoped**: In a split-pane layout where one window contains multiple connecting sessions, all will show overlays simultaneously when the window is active. This is expected behavior (each session in the active window should show its own connection state). It is not a regression — the original bug was overlays on *inactive* windows, not on active windows with multiple sessions.

---

## Dependency Visualization

```
Story 1.1.1 (guard in ConnectingPlaceholder)
    └── Task 1.1.1a: Add !active guard
    └── Task 1.1.1b: Update unit tests

Story 1.1.2 (verify window-switch behavior)
    depends on: Story 1.1.1
    └── Task 1.1.2a: Manual verification / E2E smoke
```

---

## Phase 1: Suppress Connecting Overlay for Inactive Windows

### Epic 1.1: Connecting Overlay Active-Window Guard

**Goal**: The "Connecting…" overlay is only rendered when the window is active (`active=true`), so background keep-alive windows never show a persistent stuck overlay.

#### Story 1.1.1: Add `!active` guard to `ConnectingPlaceholder`

**As a** user viewing the sessions grid on mobile remote access, **I want** background session panes to not show a persistent "Connecting…" overlay, **so that** I can see the grid without every pane looking broken.

**Acceptance Criteria**:

1. When a window is inactive (`active=false`), `ConnectingPlaceholder` renders nothing (returns `null`), regardless of session connection states.
   - *Given* a sessions page with 3 windows where only Window 1 is active, and all sessions in Windows 2 and 3 have `TerminalConnectionStatus = "connecting"`, *When* the page renders, *Then* Windows 2 and 3 show no "Connecting…" overlay.

2. When a window is active (`active=true`), `ConnectingPlaceholder` renders the overlay for sessions with `status !== "connected"`.
   - *Given* Window 1 is active with two sessions: Session A with `status="connecting"`, Session B with `status="connected"`, *When* the page renders, *Then* the overlay shows "Connecting Session A…" and no entry for Session B.

3. When the user switches to a previously-inactive window, the connecting overlay appears immediately if any session in that window has `status !== "connected"`.
   - *Given* Window 2 is inactive (no overlay), and Session X in Window 2 has `status="connecting"`, *When* the user clicks Window 2 making it active, *Then* the "Connecting Session X…" overlay appears on Window 2 within the same render cycle.

4. Existing `ConnectingPlaceholder` unit tests continue to pass.
   - *Given* the existing test suite for `ConnectingPlaceholder`, *When* `bun run test -- ConnectingPlaceholder`, *Then* all tests pass with no new failures.

5. `useConnectingAnnouncements` behavior is unchanged (screen-reader announcements remain gated on `active`).
   - *Given* a window with `active=false` and a session stuck in `status="connecting"`, *When* 1001ms elapses, *Then* no ARIA announcement is made (pre-existing behavior preserved).

**Files**:
- `web-app/src/components/window/ConnectingPlaceholder.tsx`

**Cost class**: XS

##### Task 1.1.1a: Add early-return guard on `!active` in `ConnectingPlaceholder` (XS)
In `ConnectingPlaceholder.tsx`, the current code (verified by reading the file) at lines 34-35 is:
```tsx
  const pending = items.filter((i) => i.status !== "connected");
  if (pending.length === 0) return null;
```
All React hooks (`useTerminalConnectionStatuses` line 25, `useMemo` lines 26-31, `useConnectingAnnouncements` line 32) are called before this point. Replace line 35 with the combined guard:
```tsx
  if (!active || pending.length === 0) return null;
```
This satisfies the React hooks rules (the guard is after all hook calls). `useSyncExternalStore` inside `useTerminalConnectionStatuses` reads synchronously during render — when `active` flips from `false` to `true` (window switch), the statuses are read in the same render cycle, so the overlay appears immediately with no async gap.

- Files: `web-app/src/components/window/ConnectingPlaceholder.tsx`

##### Task 1.1.1b: Update unit tests to cover `active=false` suppression (XS)
Test file confirmed at: `web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx`
Add tests:
1. `active=false` with all sessions "connecting" → renders nothing (no `data-testid="connecting-placeholder"`)
2. `active=false` with mixed connected/connecting → renders nothing
3. `active=true` with all sessions "connecting" → renders overlay (existing case, verify not broken)
4. `active` transitions: initially `false`, re-render with `true` → overlay appears

- Files: `web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx`

#### Story 1.1.2: Verify window-switch behavior end-to-end

**As a** developer, **I want** confirmation that switching to an inactive window correctly shows/hides the connecting overlay, **so that** no regression is introduced in the window-switching UX.

**Acceptance Criteria**:

1. Manual smoke test on mobile remote access (`:8444`): opening a session grid with 3+ sessions shows no "Connecting…" on background windows; clicking a window shows the overlay if the terminal hasn't connected yet.
   - *Given* 3 sessions loaded in 3 separate windows on mobile remote access, *When* the app loads, *Then* only the active (front) window may show "Connecting…"; the other two show their last-known state or nothing.

2. `bun run test -- ConnectingPlaceholder` passes (from Story 1.1.1).

**Files**:
- None (verification only; no code changes)

**Cost class**: XS

##### Task 1.1.2a: Run unit test suite for affected component (XS)
```bash
cd web-app && bun run test -- --testPathPatterns="ConnectingPlaceholder" --no-coverage
```
Verify all tests pass. If any existing test fails, diagnose and fix before merging.

- Files: N/A (read-only verification)

---

## Effort Estimate

| Story | Raw tokens (est.) | Output share | Price-weighted cost units | Cost class |
|-------|-------------------|-------------|--------------------------|------------|
| 1.1.1 (guard + tests) | ~8k in, ~1k out | 12% | 1.5 | XS |
| 1.1.2 (verify) | ~2k in, ~0.2k out | 10% | 0.3 | XS |
| **Total** | ~10k | | **1.8** | XS |

**Critical path**: 1 agent wave — Story 1.1.1 is a single-file change; 1.1.2 is verification only.

**Overrun checkpoint**: If `ConnectingPlaceholder.test.tsx` doesn't exist and needs to be created from scratch, add ~0.5 cost units.

**Wall-clock blockers**: None — no owner decisions, no soak windows, no CI gating beyond standard PR checks.
