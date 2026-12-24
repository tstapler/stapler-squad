# Research: fix-more-sheet-coloring

## Root Cause

**File**: `web-app/src/components/layout/BottomNav.css.ts`

Two CSS rules use the wrong surface token:

```ts
// line 10 — bottom nav bar
export const nav = style({
  background: vars.color.background,   // BUG: same as page background
  ...
});

// line 174 — More sheet panel
export const moreSheet = style({
  background: vars.color.background,   // BUG: same as page background
  ...
});
```

The desktop `DrawerNav.css.ts` correctly uses `vars.color.cardBackground`:
```ts
export const drawer = recipe({
  base: {
    background: vars.color.cardBackground,  // CORRECT
    ...
```

On every theme where `background` ≠ `cardBackground`, the DrawerNav is visually
elevated above the page; the mobile More sheet is not. The Grimdark screenshot
confirms this — the near-black page (#0c0a08) and near-black sheet (#0c0a08) are
indistinguishable.

## Token Values Per Theme

| Theme | background | cardBackground | delta |
|---|---|---|---|
| light | #ffffff | #f9f9f9 | 6/255 |
| dark | #0a0a0a | #1a1a1a | 16/255 — meaningful |
| matrix | #000000 | #0a0a0a | 10/255 |
| cyberpunk77 | #0d0d1a | #12122a | 5/255 |
| **grimdark** | **#0c0a08** | **#1a1510** | **~14/255 — clearly visible** |
| clean | #0f1117 | #161b22 | ~7/255 |

The delta is largest in the dark and grimdark themes — exactly where the bug is most
visible. The screenshot is grimdark.

## WCAG AA Impact of Switching to cardBackground

The WCAG-AA comments in theme.css.ts show that `textMuted` was explicitly calibrated
for `cardBackground`, not `background`:

```
// grimdark theme.css.ts line 529:
textMuted: "#a08870", /* was #786858 — 3.38:1 fails WCAG AA on #1a1510; #a08870 = 5.39:1 ✅ */
```

`#1a1510` is `cardBackground` in the grimdark theme. The token was set to meet AA on
the card surface. Switching the More sheet and nav bar to `cardBackground` brings them
into the token-design intent. The old `background` (#0c0a08) has even higher contrast
(darker) so there is no regression — only improvement.

## Existing Tests — No Impact

- `web-app/src/components/layout/__tests__/BottomNav.test.tsx` — behavioral only,
  zero `getComputedStyle` or CSS-token assertions; unaffected.
- `web-app/src/styles/__tests__/overlayContrastTokens.test.ts` — checks specific pairs
  (onPrimaryFill/primary, Approve/Deny buttons, stuck chips). Does not test nav item
  colors on the More sheet surface. No test changes needed.
- No Jest snapshot tests exist for BottomNav layout (confirmed: grep for `toMatchSnapshot`
  in `web-app/src/components/layout` returns nothing).
- E2E tests (`auth-token-mode.spec.ts`, etc.) test behavior (sign-out flow, more sheet
  opens), not background colors.

## Secondary Observations

1. `moreSheetUtilitySection` has only `borderTop` and `marginTop` — no background.
   The slight visual difference in the screenshot between the main items and the utility
   section is from the rounded top corner of `moreSheet` creating a shadow artifact.

2. The notification badge (`notificationBadge`) uses `vars.color.textMuted` as its
   background with a 30% darkening overlay. Its ring shadow uses `vars.color.background`
   (`boxShadow: 0 0 0 2px ${vars.color.background}`). After the fix, the ring should
   use `cardBackground` to match the new nav bar surface, otherwise the ring color
   creates a halo that exposes the old surface color. This is a secondary fix.

3. No new contrast check is needed: `overlayContrastTokens.test.ts` already covers
   the `cardBackground` surface for the tokens that matter. A comment referencing
   this design decision in the CSS file is sufficient.
