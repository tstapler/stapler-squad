# Requirements: fix-rpp-dropdown-ci-overflow

**Item**: RPP-007/008 CI-only Bun e2e failure — repo-path-picker dropdown overflows modal at 390×844  
**Date**: 2026-11-04  
**Status**: Triage

---

## Background

T-E2E-RPP-007 (Parent Directory field) and T-E2E-RPP-008 (Existing Worktree Path field) in
`tests/e2e/repo-path-picker-parity.spec.ts` fail on every CI Bun build run while the
`e2e (Next build)` job is clean. Observed across multiple runs:
- main: 40184788547  
- PR runs: 40186721634, 40188338762, 40279188984

```
expect(rects.dropdown.bottom).toBeLessThanOrEqual(rects.modal.bottom)
Expected: <= 759.578125   Received: 801.390625      (390×844 viewport, chromium and chromium-dom)
```

The dropdown renders ~42 px past the visible bottom of the Omnibar modal panel. Local Bun
builds pass, so the layout depends on something that differs in CI: font metrics, the number
of sessions that accumulate in the shared CI test-server instance (more rows = taller
dropdown approaching its 200px max-height), or a subtle vanilla-extract CSS processing
difference between the Bun and Next build pipelines.

This is **not** a flake: it reproduces across all four recorded CI runs and on two Chromium
browser projects. The Next build passes everywhere because its vanilla-extract CSS
processing keeps the modal content slightly more compact.

## Root Cause

The Omnibar modal has `maxHeight: 80vh` (675px at 844px viewport) and `overflowY: auto`.
The overlay adds `paddingTop: 10vh` (84px), so the modal's bottom edge sits at y ≈ 759px —
exactly the failing bound. `RepoPathInput`'s dropdown wrapper is `position: absolute` with
`top: calc(100% + 2px)`, always opening downward. When the RepoPathInput is positioned near
the bottom of the modal (which happens with longer forms, CI font sizes, or accumulated
session history), the dropdown's 200px max-height causes its bottom to exceed the modal's
visible bottom edge.

The original implementation plan (`project_plans/repo-path-picker-parity/implementation/plan.md`)
anticipated this scenario as Task 3.1.1f-contingency but left it conditional on a CI failure
being detected. That failure is now confirmed and consistent.

## Scope

**In scope:**
- Implement the open-upward CSS fallback in `RepoPathInput.tsx` and `RepoPathInput.css.ts`
  so the dropdown opens upward when insufficient space exists below the input field within
  its nearest scrolling container (specifically the Omnibar modal's `overflow: auto` box).
- Make T-E2E-RPP-007 and T-E2E-RPP-008 green on CI Bun builds without altering the tests
  themselves.

**Out of scope:**
- Workarounding via `bun-expected-diff.json` (the overflow is a real UX defect, not an
  expected Bun/Next visual difference).
- Changing the test assertions or the test viewport size.
- Fixing the Next-vs-Bun CSS rendering discrepancy at its source (font/rendering pipeline).

## Requirements

**R1 — Dropdown clipping eliminated at 390×844:**  
When the dropdown's natural downward position would cause its bottom to exceed the modal
panel's visible bottom (`modal.bottom` from `getBoundingClientRect()`), the dropdown opens
upward (`bottom: calc(100% + 2px)` instead of `top: calc(100% + 2px)`). This must hold for
both the Parent Directory field (T-E2E-RPP-007) and the Existing Worktree Path fallback
field (T-E2E-RPP-008).

**R2 — Default downward behavior preserved:**  
When there is sufficient space below the input, the dropdown continues to open downward, as
it does today in all existing consumers: `BacklogItemForm`, `WorkflowForm`, `LocalFileBrowser`,
`NewShellDialog`. No regression to their existing visual behavior.

**R3 — Implementation uses `data-*` attribute + CSS selector convention:**  
Per the existing `data-placement` pattern in `ToastStack.tsx` and the repo's css-architecture
rules, the placement decision is surfaced as a `data-placement` attribute on the dropdown
wrapper (e.g. `data-placement="above"` or unset/omitted for the default downward case).
The CSS flips position via a `selectors` block keyed on that attribute. No inline `style={{}}`
overrides.

**R4 — Space calculation uses the nearest scrolling container:**  
The heuristic must compare the input's bottom (`getBoundingClientRect().bottom`) against the
nearest ancestor with `overflow: auto` or `overflow: scroll` (the Omnibar modal), not the
raw viewport height. Using the viewport alone would leave enough apparent space (844 − input.bottom)
even when the modal clips the dropdown at 759px.

**R5 — CI Bun e2e jobs green, no existing tests broken:**  
After the fix, `T-E2E-RPP-007` and `T-E2E-RPP-008` must pass consistently on CI Bun builds.
The existing passing Next build runs must continue to pass. The existing
`session-create-new-project.spec.ts`, `session-create-existing-worktree.spec.ts`, and all
consumer unit tests for `RepoPathInput` must remain green.

## Acceptance Criteria

| ID | Criterion |
|----|-----------|
| AC1 | `T-E2E-RPP-007` passes on CI Bun builds (chromium and chromium-dom) without modifying the test. |
| AC2 | `T-E2E-RPP-008` passes on CI Bun builds (chromium and chromium-dom) without modifying the test. |
| AC3 | `RepoPathInput`'s dropdown defaults to opening downward (downward behavior unchanged for all current consumers). |
| AC4 | Placement flip uses `data-placement="above"` on the dropdown wrapper div and a CSS `selectors` block — no inline styles. |
| AC5 | The space calculation queries the nearest scrolling ancestor, not the raw viewport. |
| AC6 | The existing consumer test suites (`BacklogItemForm`, `WorkflowForm`, `LocalFileBrowser`, `NewShellDialog`) continue to pass. |
| AC7 | The existing `session-create-new-project.spec.ts` and `session-create-existing-worktree.spec.ts` e2e suites pass unmodified. |
