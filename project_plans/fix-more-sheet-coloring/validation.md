# Validation: fix-more-sheet-coloring

## AC Checklist

| AC | Verification method | Status |
|---|---|---|
| 1. moreSheet uses cardBackground | Read BottomNav.css.ts after edit; confirm token | pending |
| 2. nav bar uses cardBackground | Read BottomNav.css.ts after edit; confirm token | pending |
| 3. All six themes pass visual check | Manual instance + browser resize <900 px | pending |
| 4. No hardcoded hex colors introduced | grep for hex literals in edited region | pending |
| 5. Jest tests pass | bunx jest BottomNav.test.tsx overlayContrastTokens.test.ts | pending |
| 6. WCAG AA maintained | token comments confirm textMuted calibrated for cardBackground | pending |

## Risk Assessment

**Low risk.** Two CSS token swaps (background → cardBackground) and one cosmetic ring
shadow swap — both token values are standard design-system tokens already consumed by
dozens of other components, and DrawerNav has used `cardBackground` since its creation
with no WCAG regressions.

The only scenario that could cause a regression: if any test reads the CSS variable
value at runtime and asserts `vars.color.background`. Confirmed: no such assertion
exists in BottomNav.test.tsx or any overlayContrastTokens test.

## Rollback

Revert the three token references in BottomNav.css.ts to `vars.color.background`.
No database, API, or generated-code changes are involved.

## Notes

- The Grimdark theme `textMuted` comment (`#a08870 = 5.39:1 on #1a1510`) explicitly
  cites cardBackground as the target surface — confirming that existing token values
  were designed for this exact change.
- The light theme delta between `background` (#ffffff) and `cardBackground` (#f9f9f9)
  is subtle but matches DrawerNav behavior — intentional design system parity.
- No new contrast tests are required; the existing `overlayContrastTokens.test.ts`
  covers the token pairs that matter. A comment in the edited lines pointing to the
  DrawerNav as the precedent is sufficient documentation.
