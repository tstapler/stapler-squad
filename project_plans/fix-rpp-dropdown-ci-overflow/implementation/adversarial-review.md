# Adversarial Review: fix-rpp-dropdown-ci-overflow

**Date**: 2026-11-04  
**Verdict**: APPROVE WITH MINORS

## Summary

The plan correctly identifies the root cause (downward-only absolute-positioned dropdown
clipped by the Omnibar modal's `maxHeight: 80vh; overflowY: auto` box at 390×844) and
the appropriate fix (the contingency from the original RPP plan: open-upward via
`data-placement="above"`). The scope is narrow, the approach matches established convention,
and the risk is low.

## Blockers

None.

## Concerns

**C1: `useLayoutEffect` behavior in jsdom (test environments)**  
`useLayoutEffect` in jsdom (jest) fires synchronously during `act()`, and
`getBoundingClientRect()` returns zeros by default. The check becomes
`containerRef.current.getBoundingClientRect().bottom + 200 > scrollParentBottom`
= `0 + 200 > 0` = `true`, so `placementAbove` is always set to `true` in existing unit
tests. This adds `data-placement="above"` to the wrapper in jsdom renders. No existing
test asserts the absence of this attribute, so no test breaks — but the behavior diverges
from production silently.

**Mitigation (acceptable)**: The plan notes this explicitly in the Adversarial Check
section. No existing test is broken. If a future test needs to assert downward placement,
it would need to mock `getBoundingClientRect`. This is acceptable for a visual/CSS concern
that isn't unit-testable in jsdom anyway.

**C2: First-open flash risk**  
`useLayoutEffect` fires after the DOM mutation but before the browser repaints. However,
React's rendering pipeline with Concurrent Mode may still paint the initial downward state
for one frame before the layout effect fires. The plan asserts "no visual flash" based on
`useLayoutEffect` semantics, which is correct in legacy sync React but may have a one-frame
gap in Concurrent Mode (React 18+). Check whether this codebase uses Concurrent Mode
(`createRoot`) or legacy (`ReactDOM.render`).

**Finding**: `web-app` uses React 18 (`"react": "^18"`) with `createRoot`, which is
Concurrent Mode. In Concurrent Mode, `useLayoutEffect` still fires before the browser
paints for the committed tree — this is a React invariant regardless of concurrency.
The concern is resolved: no visual flash.

## Minors

**M1: `getScrollParentBottom` defined inside the layout-effect callback**  
The helper is defined as a function expression inside the `useLayoutEffect` callback body.
This creates a new function object on every render that runs the effect. For a layout
effect keyed on `[open]`, this only runs when `open` changes — not on every render — so
the cost is negligible. If the linter flags the function definition style, move it outside
the component (module-level helper) since it has no closure dependencies beyond its `el`
argument.

**M2: `DROPDOWN_MAX_HEIGHT = 200` duplicates a value in `PathCompletionDropdown.css.ts`**  
The comment in the plan directs future readers to `PathCompletionDropdown.css.ts` if the
value changes. This is the minimum viable contract. A stronger option would be to export a
`DROPDOWN_MAX_HEIGHT` constant from `PathCompletionDropdown.css.ts` and import it in
`RepoPathInput.tsx`. That crosses a component boundary (UI → UI dependency) which may be
acceptable since both are in `components/ui/`. The plan's approach (comment + inline
literal) is acceptable for now; the cross-import is a followup if the value ever changes
and the comment is missed.

**M3: No explicit unit test for the placement logic**  
The plan adds no unit test for `placementAbove` state transitions. This is defensible
because: (a) jsdom's zero `getBoundingClientRect` values make it impossible to test the
"downward" branch without mocking, (b) the CI Bun e2e test IS the integration test, and
(c) the fix is a small, self-contained CSS attribute toggle with no business logic. If a
visual regression test framework (Storybook/Percy) is ever added, the story in
`RepoPathInput.stories.tsx` would be the right place to add a scroll-parent scenario.

## Verdict

The plan is correct, minimal, and low-risk. The implementation in Tasks 1–3 is straightforward;
Tasks 4–6 are verification steps. No blockers. Ship.
