# Research Findings: fix-rpp-dropdown-ci-overflow

**Date**: 2026-11-04

## Why the Failure Is CI-Bun-Only

Three compounding factors create the gap only on CI Bun builds:

### 1. Modal geometry at 390×844
- Overlay: `paddingTop: 10vh` = 84.4px. Modal: `maxHeight: 80vh` = 675.2px.  
- Modal bottom in viewport = 84.4 + 675.2 = **759.6px** (matches `rects.modal.bottom = 759.578125`).
- The modal fills its max-height, so any content that doesn't fit scrolls inside.

### 2. The dropdown always opens downward
`RepoPathInput.css.ts → dropdownWrapper` has `top: "calc(100% + 2px)"` with no upward
fallback. If the RepoPathInput container is at y ≈ 724px within the scrolled modal content,
the dropdown top is at y ≈ 760px and its bottom at y ≈ 760 + 42 ≈ 802px — past the
modal's clip edge.

### 3. CI environment differences that push RepoPathInput lower
- **Accumulated sessions**: The CI test server accumulates sessions from prior test runs in
  the shared `--test-dir` instance. More sessions → more history rows → `PathCompletionDropdown`
  reaches closer to its `maxHeight: 200` limit, increasing the visible dropdown height.
- **Font stack**: The CI environment uses a different or absent monospace font for
  `vars.font.mono` (used in the `RepoPathInput` input style). Fallback fonts can render at
  slightly different metrics, making the form taller.
- **Bun CSS processing**: The Bun build uses a different vanilla-extract pipeline than
  `@vanilla-extract/next-plugin`. Subtle differences in generated class names, specificity,
  or computed style application can shift layout by a few pixels.

None of these alone causes the failure; together they push the RepoPathInput far enough
down the form that the downward dropdown escapes the modal's visible area.

## Why the Next Build Passes

The Next build's `@vanilla-extract/next-plugin` processes CSS at build time and generates
identical class names and CSS custom properties, but the specifics of how fonts/spacing
compute in the CI runner have kept the form just compact enough that the dropdown fits.
This is a fragile coincidence, not a robust guarantee — the form layout could shift with
any new field added above the RepoPathInput in OmnibarCreationPanel.

## Component Interactions

```
Omnibar.tsx (overlay, role="dialog", paddingTop: 10vh)
  └─ modal div (maxHeight: 80vh, overflowY: auto, overflowX: hidden, position: relative)
       └─ OmnibarCreationPanel.tsx (form content, scrollable)
            └─ ... form fields ...
            └─ RepoPathInput container (position: relative)
                 ├─ <input> (focusable)
                 └─ dropdownWrapper (position: absolute, top: calc(100%+2px), zIndex: dropdown)
                      └─ PathCompletionDropdown (ul, maxHeight: 200, overflowY: auto)
```

The `dropdownWrapper` is `position: absolute` relative to the `RepoPathInput` container div.
Since the container is inside the modal's scroll area, the dropdown scrolls with the form
content. After `scrollIntoView`, the dropdown top is in the viewport, but its bottom can
still exceed the modal's clip edge if the remaining space is less than 200px.

## Planned Contingency (from original project_plans/repo-path-picker-parity/implementation/plan.md)

Task 3.1.1f-contingency specified this exact fix:
- In `RepoPathInput.tsx`, use a `useLayoutEffect` or `useEffect` keyed on `open` to check
  whether there is room below the input field within its nearest scrolling container.
- If `inputRect.bottom + dropdownMaxHeight > containerBottom`, set `data-placement="above"`
  on the dropdown wrapper; otherwise leave it unset.
- In `RepoPathInput.css.ts`, add a CSS rule: when `data-placement="above"`, flip
  `top: auto; bottom: calc(100% + 2px)`.
- Convention: the existing `data-placement` attribute pattern is confirmed used in
  `ToastStack.tsx` lines 325+, so this is established precedent in the codebase.

## Finding the Nearest Scrolling Container

The correct bound to compare against is the nearest ancestor with `overflow: auto` or
`overflow: scroll`, not the viewport. Algorithm:

```ts
function getScrollParentBottom(el: HTMLElement): number {
  let parent = el.parentElement;
  while (parent) {
    const style = window.getComputedStyle(parent);
    const overflow = style.overflow + style.overflowY;
    if (/auto|scroll/.test(overflow)) {
      return parent.getBoundingClientRect().bottom;
    }
    parent = parent.parentElement;
  }
  return window.innerHeight;
}
```

This finds the Omnibar modal's `overflowY: auto` box and returns its `getBoundingClientRect().bottom`
(≈759px at 390×844). The input's `getBoundingClientRect().bottom` + `dropdownMaxHeight`
(200px) is compared against this bound. If it exceeds, `data-placement="above"` is set.

## `dropdownMaxHeight` Constant

`PathCompletionDropdown.css.ts` has `maxHeight: 200` on the `dropdown` class. This is the
budget to compare against. It should be referenced as a shared constant or typed as a known
literal in the layout-effect calculation. A safe approach: use a fixed `200` in the
layout-effect (same value), documented with a comment pointing to `PathCompletionDropdown.css.ts`.

## Alternatives Considered

| Approach | Assessment |
|----------|-----------|
| Add entry to `bun-expected-diff.json` | Rejected: the overflow is a real UX defect on mobile, not a Bun/Next visual parity difference. The description confirms this is the "real Bun-vs-Next layout difference rather than flake or drift." |
| Use `position: fixed` for the dropdown | Rejected: breaks within scroll areas; requires knowing the absolute viewport position and re-measuring on scroll — more complex and fragile. |
| Move the dropdown outside the scroll container via a portal (`ReactDOM.createPortal`) | Valid but heavier: requires the portal target to be known, and the dropdown would need to track the input's position on scroll. Overkill for a one-modal problem when the CSS flip is 10 lines. |
| Cap modal height more aggressively or add `paddingBottom` | Rejected: would break the modal's current layout for all other content, not just the dropdown. |
| Open-upward CSS flip via `data-placement` (the contingency) | **Chosen**: matches the plan's design, uses an established convention, and is minimal in scope. |

## Risk Assessment

- **Consumer regression risk**: Low. The flip only triggers when `inputRect.bottom + 200 > scrollParentBottom`, which is a rare geometric condition in forms that scroll significantly. No existing consumer (BacklogItemForm, WorkflowForm, LocalFileBrowser, NewShellDialog) renders inside a constrained `maxHeight` scroll container the way the Omnibar does.
- **SSR risk**: The layout effect runs only in the browser (after mount), so server-rendered HTML always starts with the default downward placement. First paint may briefly show the downward dropdown before the effect fires. At `open` → `true` being triggered by user interaction (focus), there's no visible first-render flash.
- **React strict-mode double-effect**: The layout effect cleans up and re-runs. As long as it only sets state (no external side-effects), this is safe.
