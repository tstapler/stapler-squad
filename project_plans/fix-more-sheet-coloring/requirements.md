# Requirements: fix-more-sheet-coloring

## Problem Statement

The mobile "More" bottom sheet and the bottom navigation bar use `vars.color.background`
for their panel surfaces. On dark and custom themes (Grimdark confirmed in the bug
screenshot; also affects dark, matrix, cyberpunk77, clean), `vars.color.background` is
identical to the main page background, so the sliding sheet panel and nav bar have no
visual elevation or containment — they blend into the page.

The desktop `DrawerNav` correctly uses `vars.color.cardBackground` as its surface, giving
it the visual lift it needs to read as a panel on top of content. The mobile nav needs
the same treatment.

Additionally, the Grimdark theme applies `textPrimary: "#c8b89a"` (parchment) and
`textSecondary: "#a89878"` (amber) everywhere including the More sheet items and icons.
These tokens are correct for the theme, but only readable when the sheet surface is
visually distinct from the page. Fixing the surface token fixes the legibility problem.

## Source of Truth

Screenshot: mobile browser on onyx.staplerhome.internal, Grimdark theme active.
More sheet open — nav items and icons render in parchment/amber on the same near-black
background as the page, making the panel feel like it dissolves into the page.

## Affected Files

| File | What is Wrong |
|---|---|
| `web-app/src/components/layout/BottomNav.css.ts` | `moreSheet.background` and `nav.background` both use `vars.color.background` |
| `web-app/src/styles/theme.css.ts` | No changes needed — tokens are correct; the consumer picks the wrong one |

## Acceptance Criteria

1. The `moreSheet` panel uses `vars.color.cardBackground` (not `vars.color.background`) as its background surface.
2. The bottom `nav` bar uses `vars.color.cardBackground` (not `vars.color.background`) as its background surface, consistent with DrawerNav.
3. The fix is verified visually across all six themes: light, dark, matrix, cyberpunk77, grimdark, clean.
4. No hardcoded hex colors are introduced — only design-system tokens.
5. Existing Jest unit tests and Playwright e2e tests pass without modification.
6. WCAG AA contrast is maintained for all nav item text/icon colors on the new surface token in every theme.
