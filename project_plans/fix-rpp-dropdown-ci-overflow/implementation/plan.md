# Implementation Plan: fix-rpp-dropdown-ci-overflow

**Feature**: Make T-E2E-RPP-007 and T-E2E-RPP-008 pass on CI Bun builds by implementing
the open-upward fallback for `RepoPathInput`'s suggestion dropdown.  
**Date**: 2026-11-04  
**Status**: Ready for implementation  
**Parent plan**: `project_plans/repo-path-picker-parity/implementation/plan.md` Task 3.1.1f-contingency

---

## Domain Glossary

| Term | Definition |
|------|-----------|
| `dropdownWrapper` | The `<div>` rendered by `RepoPathInput.tsx` wrapping `PathCompletionDropdown`, styled by `styles.dropdownWrapper` in `RepoPathInput.css.ts`. Currently always opens downward via `top: calc(100% + 2px)`. |
| `data-placement="above"` | The attribute this fix sets on `dropdownWrapper` when there's insufficient space below the input. The CSS flips positioning to `bottom: calc(100% + 2px); top: auto`. Matches the `data-placement` convention already used in `ToastStack.tsx`. |
| Scroll parent | The nearest ancestor element whose CSS `overflow` or `overflowY` is `auto` or `scroll`. In the Omnibar case, this is the `.modal` div with `maxHeight: 80vh; overflowY: auto`. Its `getBoundingClientRect().bottom` ≈ 759px at 390×844. |
| `DROPDOWN_MAX_HEIGHT` | The `maxHeight: 200` defined in `PathCompletionDropdown.css.ts`. The layout-effect compares `inputRect.bottom + DROPDOWN_MAX_HEIGHT` against `scrollParentBottom` to decide placement. |

---

## Pattern Decisions

| Decision | Choice | Reason |
|----------|--------|--------|
| State representation | `const [placementAbove, setPlacementAbove] = useState(false)` in `RepoPathInput.tsx`, rendered as `data-placement={placementAbove ? "above" : undefined}` on `dropdownWrapper` | Minimal — no new context, no external store. The placement is a pure function of local DOM geometry. |
| Timing | `useLayoutEffect` keyed on `[open]` | `useLayoutEffect` fires synchronously after DOM mutations but before paint, preventing a one-frame flash of the wrong placement. `useEffect` would cause a brief layout jump. |
| CSS | `selectors: { '&[data-placement="above"]': { top: "auto", bottom: "calc(100% + 2px)" } }` inside `dropdownWrapper` in `RepoPathInput.css.ts` | Matches the repo's vanilla-extract `selectors` pattern. No `!important`, no inline styles. |
| Ref target | `containerRef` (already exists in `RepoPathInput.tsx`, attached to the outer `<div>`) | The ref's `getBoundingClientRect()` gives the input container's geometry. The inner `<input>` rect isn't needed; the container bottom ≈ input bottom in practice. |
| `DROPDOWN_MAX_HEIGHT` | Inline constant `200` in `RepoPathInput.tsx`, with a comment citing `PathCompletionDropdown.css.ts` | Avoids a cross-file import for a single numeric value; the comment makes it findable. If `PathCompletionDropdown.css.ts` ever changes the value, the comment directs the reader here too. |

---

## Task Breakdown

### Task 1: Add `placementAbove` state and layout effect (~10 min)

**File**: `web-app/src/components/ui/RepoPathInput.tsx`

After the `const containerRef = useRef<HTMLDivElement>(null);` line (~line 140), add:

```ts
const [placementAbove, setPlacementAbove] = useState(false);
```

After the existing `useEffect` for click-outside handling, add:

```ts
// PathCompletionDropdown.css.ts sets maxHeight: 200 on the dropdown list;
// if that changes, update this constant too.
const DROPDOWN_MAX_HEIGHT = 200;

useLayoutEffect(() => {
  if (!open || !containerRef.current) {
    setPlacementAbove(false);
    return;
  }
  const inputRect = containerRef.current.getBoundingClientRect();
  // Walk up the DOM to find the nearest scrolling ancestor (the Omnibar modal's
  // overflowY: auto box) and get its visible bottom edge in viewport coordinates.
  function getScrollParentBottom(el: HTMLElement): number {
    let parent = el.parentElement;
    while (parent) {
      const style = window.getComputedStyle(parent);
      if (/auto|scroll/.test(style.overflow + style.overflowY)) {
        return parent.getBoundingClientRect().bottom;
      }
      parent = parent.parentElement;
    }
    return window.innerHeight;
  }
  const scrollParentBottom = getScrollParentBottom(containerRef.current);
  setPlacementAbove(inputRect.bottom + DROPDOWN_MAX_HEIGHT > scrollParentBottom);
}, [open]);
```

**Why `useLayoutEffect`**: Fires synchronously after DOM paint, before the browser repaints,
so the dropdown renders in the correct direction from the start — no visual flash.

**Why clean up to `false` when `!open`**: Resets placement on close so the next open starts
fresh (the form might have scrolled to a different position between opens).

### Task 2: Wire `data-placement` attribute to `dropdownWrapper` (~2 min)

**File**: `web-app/src/components/ui/RepoPathInput.tsx`

Change:
```tsx
<div className={styles.dropdownWrapper}>
```
to:
```tsx
<div className={styles.dropdownWrapper} data-placement={placementAbove ? "above" : undefined}>
```

No other JSX changes. `placementAbove` starts `false`, so existing behavior is the default.

### Task 3: Add the CSS flip rule (~3 min)

**File**: `web-app/src/components/ui/RepoPathInput.css.ts`

Change `dropdownWrapper` from:
```ts
export const dropdownWrapper = style({
  position: "absolute",
  top: "calc(100% + 2px)",
  left: 0,
  right: 0,
  zIndex: zIndex.dropdown,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  boxShadow: "0 4px 12px rgba(0, 0, 0, 0.15)",
  overflow: "hidden",
  background: vars.color.cardBackground,
});
```
to:
```ts
export const dropdownWrapper = style({
  position: "absolute",
  top: "calc(100% + 2px)",
  left: 0,
  right: 0,
  zIndex: zIndex.dropdown,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  boxShadow: "0 4px 12px rgba(0, 0, 0, 0.15)",
  overflow: "hidden",
  background: vars.color.cardBackground,
  selectors: {
    '&[data-placement="above"]': {
      top: "auto",
      bottom: "calc(100% + 2px)",
    },
  },
});
```

This is the entire CSS change — additive only.

### Task 4: Run the failing tests locally on a Bun build, confirm green (~varies)

Reproduce the CI condition locally:
1. Seed multiple sessions to push history toward the MAX_HISTORY=5 limit:
   ```bash
   mkdir -p ~/.stapler-squad/manual-builds/manual-1
   go build -o ~/.stapler-squad/manual-builds/manual-1/stapler-squad .
   PORT=62871 STAPLER_SQUAD_INSTANCE=rpp-ci-repro STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1 \
     ~/.stapler-squad/manual-builds/manual-1/stapler-squad --tmux-keep-server &
   ```
2. Create 5+ sessions via API to populate history
3. Build the Bun web-app: `cd web-app && bun run build`
4. Run the failing specs: `cd tests/e2e && npx playwright test repo-path-picker-parity.spec.ts`
5. Confirm T-E2E-RPP-007 and T-E2E-RPP-008 pass

If reproduction locally is infeasible, CI is the ground truth — push to a branch and
watch the Bun e2e job.

### Task 5: Run existing consumer unit tests to confirm no regression (~5 min)

```bash
cd web-app && bunx jest --no-coverage --testPathPatterns="RepoPathInput.test"
cd web-app && bunx jest --no-coverage --testPathPatterns="BacklogItemForm.test"
cd web-app && bunx jest --no-coverage --testPathPatterns="WorkflowForm.test"
cd web-app && bunx jest --no-coverage --testPathPatterns="LocalFileBrowser.test"
cd web-app && bunx jest --no-coverage --testPathPatterns="NewShellDialog.test"
```

All must pass. The `useLayoutEffect` runs only in the browser; jest's jsdom environment
either stubs it or runs it in a compatible mode — the existing tests don't assert placement
direction, so there's no new failure path.

### Task 6: Verify existing e2e suites pass (~5 min)

```bash
cd tests/e2e && npx playwright test session-create-new-project.spec.ts
cd tests/e2e && npx playwright test session-create-existing-worktree.spec.ts
```

Both must pass unmodified. The CSS change is additive (no existing style is removed), and
no existing locators are affected.

---

## Files Changed

| File | Change Type | Summary |
|------|-------------|---------|
| `web-app/src/components/ui/RepoPathInput.tsx` | Modify | Add `placementAbove` state, `useLayoutEffect` geometry check, `data-placement` attribute |
| `web-app/src/components/ui/RepoPathInput.css.ts` | Modify | Add `selectors['&[data-placement="above"]']` to `dropdownWrapper` |

No new files. No test file changes. No backend changes.

---

## Risk Control

- **Feature flag**: None — this is a pure CSS/layout fix with no behavior fork.
- **Rollback**: Revert the two files. No data migration.
- **Consumer impact**: The layout effect runs only when `open === true` (dropdown visible).
  Consumers that never render inside a constrained scroll container will see `scrollParentBottom`
  = `window.innerHeight` and always set `placementAbove = false`, identical to today's behavior.

---

## Adversarial Check

**Q: Does `useLayoutEffect` have a jest issue?**  
In jest/jsdom, `useLayoutEffect` fires synchronously in test renders (React calls it via
`act()`). The existing `RepoPathInput.test.tsx` tests use `jsdom`'s `getBoundingClientRect`
which returns zeros by default — `inputRect.bottom + 200 > 0` is `200 > 0 = true`, meaning
`placementAbove` would be set to `true` in jsdom tests. This would add `data-placement="above"`
to the wrapper but would not break any existing test assertions (no test checks the wrapper's
`data-placement` attribute, and the CSS flip is a visual concern not measurable in jsdom).
If a test needs to assert `placementAbove === false`, it would need to mock
`getBoundingClientRect` — but no existing test requires this, so it's not a concern now.

**Q: Does the upward dropdown cover the input label?**  
At `bottom: calc(100% + 2px)`, the dropdown's bottom edge is 2px above the container top.
The label is rendered by `OmnibarCreationPanel.tsx` above the `RepoPathInput` container. The
dropdown would overlay the label if the available space above the input is less than the dropdown
height. At 390×844 with the form in the Omnibar, there's typically 300–400px above the input
(the form header, radio group, etc.). The dropdown max-height is 200px, so it fits above without
covering the label.

**Q: What if the scroll parent is `document.body` or `html` (no constrained ancestor)?**  
The `while (parent)` loop terminates at the `<html>` element. If no ancestor has
`overflow: auto/scroll`, the function returns `window.innerHeight`. Then
`inputRect.bottom + 200 > window.innerHeight` is very unlikely (would need the input to be
within 200px of the bottom of the full viewport). In practice, the Omnibar modal is always
the scroll parent for these two fields, so this fallback is a robustness guard only.

## Implementation deviations

- Placement uses the list's measured `offsetHeight` (not a fixed 200) and opens upward only when there is also more room above; the effect re-runs when the row count changes, because entries arrive after open.
- Added unit tests (RepoPathInput) and e2e T-E2E-RPP-009/010 for placement.
- Placement is not re-measured if the panel is scrolled while the list is open.

Also fixed here: a late `getSessionDefaults` reply overwrote a typed Parent Directory (`OmnibarCreationPanel.tsx`), which failed T-E2E-NP-003.
