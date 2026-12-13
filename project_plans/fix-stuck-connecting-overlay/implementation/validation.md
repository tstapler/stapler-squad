# Validation Plan: fix-stuck-connecting-overlay

**Date**: 2026-11-30

## Happy Path Scenario

Given a session grid with two windows where Window A is active (connected sessions) and Window B is inactive (cold, never-focused sessions), when the user views the grid, then Window B renders with no "Connecting…" overlay; when the user focuses Window B, the overlay appears immediately and disappears once the terminal connects.

---

## Requirement → Test Mapping

The fix is a one-line change to `ConnectingPlaceholder.tsx` (line 35):
```
if (!active || pending.length === 0) return null;
```

All tests live in `web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx`.

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| AC1 — inactive windows never show overlay (happy) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_RenderNull_When_ActiveIsFalseAndAllSessionsConnecting` | Unit | `active=false`, two sessions with no published status (default `"connecting"`) → `container.toBeEmptyDOMElement()` |
| AC1 — inactive windows never show overlay (edge: mixed states) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_RenderNull_When_ActiveIsFalseAndMixedConnectingAndFailed` | Unit | `active=false`, one session `"connecting"` + one `"failed"` → `container.toBeEmptyDOMElement()` (failed UI also suppressed for inactive windows) |
| AC2 — active window overlay resolves once connected (happy) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowAndThenHide_When_ActiveAndTerminalEventuallyConnects` | Unit | `active=true`, session starts `"connecting"` → overlay present; `setTerminalConnectionStatus("a", "connected", fn)` inside `act` → `queryByTestId("connecting-placeholder")` is `null` |
| AC2 — active window overlay persists while still connecting (edge) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_MaintainOverlay_When_ActiveAndSessionStaysConnecting` | Unit | `active=true`, session stays `"connecting"` after 2 s (`jest.advanceTimersByTime(2000)`) → overlay still visible |
| AC3 — sibling inactive windows do not render overlay (happy) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_RenderNull_For_InactiveInstance_When_ActiveSiblingExists` | Unit | Render two `ConnectingPlaceholder` components in the same tree: `active=true` for Window A, `active=false` for Window B, both with sessions in `"connecting"` state → only Window A's placeholder is in the DOM |
| AC3 — active window overlay unaffected by inactive siblings (edge) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowOverlay_For_ActiveWindow_Regardless_Of_InactiveSiblings` | Unit | Same two-instance setup as above → `getByTestId("connecting-placeholder")` appears exactly once (from the active instance) |
| AC4 — session never focused never shows overlay (happy) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_NeverRenderOverlay_When_WindowNeverActivated` | Unit | Render with `active=false`, advance timers by 10 s, re-render again with `active=false` → `container.toBeEmptyDOMElement()` throughout |
| AC4 — overlay appears on first activation after cold start (edge) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowOverlay_OnFirstActivation_After_MountingInactive` | Unit | Render with `active=false` → empty DOM; re-render with `active=true`, session still `"connecting"` → overlay appears within same render cycle |
| AC5 — active window flash preserved for cold terminal (happy) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowConnectingText_When_ActiveAndNoStatusPublished` | Unit | `active=true`, no status published for session (map has no entry, default is `"connecting"`) → renders `"Connecting api..."` text |
| AC5 — overlay reappears correctly when window re-activates (edge) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowOverlay_When_ReactivatedWithStillConnectingSession` | Unit | Render with `active=true` → overlay visible; re-render `active=false` → empty; re-render `active=true` → overlay visible again (session never connected between cycles) |
| AC6 — existing test suite passes unchanged | `ConnectingPlaceholder.test.tsx` | _(7 pre-existing tests — run as-is)_ | Regression | `bun run test -- --testPathPatterns="ConnectingPlaceholder" --no-coverage` exits 0 with all existing cases: `placeholder_should_BeSilentAndShowTitle_When_PaneConnecting`, `…AnnounceStillConnectingOnce_When_PaneNotConnectedAfter1s`, `…SummarizeCount_When_MultiplePanesStillConnecting`, `…NotAnnounceAndRenderNothing_When_AllConnectedBefore1s`, `…NotAnnounce_When_WindowHidden`, `…ShowFailureAndRetry_When_TerminalFailed`, `…UpdateToConnectedAndHide_When_StatusPublished` |

---

## UX Acceptance Tests

These are behavioral acceptance checks exercised through unit tests in Jest + RTL (there is no external data store or separate server, so integration/E2E tests are not needed; a manual smoke test is listed for UX3 as an advisory).

| UX Criterion | Test File | Test Name | Tool | Steps |
|---|---|---|---|---|
| UX1 — Background windows show no overlay | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowNoOverlay_When_InactiveAndAllSessionsConnecting` | Jest/RTL | Render `<ConnectingPlaceholder sessions={[A, B]} active={false} />`; assert `container.toBeEmptyDOMElement()` |
| UX2 — Active window overlay appears and clears on connect | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowAndRemoveOverlay_When_ActiveWindowSessionTransitionsToConnected` | Jest/RTL | Render with `active=true`; assert overlay present; `act(() => setTerminalConnectionStatus("a", "connected", fn))`; assert `queryByTestId("connecting-placeholder")` is null |
| UX3 — Overlay appears immediately on window focus (no delay) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowOverlayImmediately_When_PropChangesFromInactiveToActive` | Jest/RTL | Render with `active=false` → empty; `rerender(<ConnectingPlaceholder sessions={[A]} active={true} />)` → overlay present without any timer advance; advisory manual smoke: click a cold background window in the browser and confirm overlay appears in that same paint |
| UX4 — Failed sessions show accessible retry UI when window active | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_ShowFailedUIWithRetry_When_ActiveAndSessionFailed` | Jest/RTL | `setTerminalConnectionStatus("a", "failed", retryFn)`; render `active=true`; assert `getByText("Could not connect to api")`; assert `getByRole("button", { name: "Retry" })` is in document; `fireEvent.click(retryButton)`; assert `retryFn` called once |
| UX5 — No ARIA live-region on overlay (screen readers silent) | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_NotHaveAriaLiveOrRoleAlert_When_ActiveAndConnecting` | Jest/RTL | Render `active=true` with connecting session; `getByTestId("connecting-placeholder")`; assert `.closest("[aria-live],[role=status],[role=alert]")` is null (mirrors existing `placeholder_should_BeSilentAndShowTitle_When_PaneConnecting` pattern) |
| UX6 — Overlay does not trap pointer events | `ConnectingPlaceholder.test.tsx` | `ConnectingPlaceholder_should_HavePointerEventsNone_On_Root_When_ShowingConnectingOverlay` | Jest/RTL | Render `active=true` with connecting session; `getByTestId("connecting-placeholder")`; assert computed style `pointerEvents === "none"` (the `placeholderRoot` CSS class applies `pointerEvents: "none"` per `ConnectingPlaceholder.css.ts`) |

---

## Test Stack

- **Unit**: Jest + React Testing Library (RTL)
- **Integration**: N/A — no data store or external call; `terminalConnectionStatus.ts` is an in-memory module-level Map, exercised directly via its exported `setTerminalConnectionStatus`/`clearTerminalConnectionStatus` helpers
- **E2E / UX**: Manual checklist (advisory only; UX3 is the one scenario where a brief browser smoke test adds confidence beyond RTL)

---

## Coverage Targets and How to Measure

| Stack | Coverage command | Target |
|---|---|---|
| TypeScript/Jest | `cd web-app && bun run test -- --coverage --testPathPatterns="ConnectingPlaceholder"` | ≥80% line coverage on `ConnectingPlaceholder.tsx` |

After the guard is added, the new branch (`!active`) is executed by AC1/AC4/UX1/UX3 test cases. The existing `placeholder_should_NotAnnounce_When_WindowHidden` test already renders `active=false` — it should be extended to also assert `container.toBeEmptyDOMElement()` to cover the new render path, or the new AC1 happy-path test covers it on its own.
