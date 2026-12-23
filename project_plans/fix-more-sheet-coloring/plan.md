# Plan: fix-more-sheet-coloring

## Approach

Two-line CSS token swap in `BottomNav.css.ts` + one secondary ring-shadow fix.
No theme token changes, no new tests (existing tests unaffected). Total surface
area: one file, three token references.

## Tasks

### T1 — Swap moreSheet background to cardBackground (5 min)

**File**: `web-app/src/components/layout/BottomNav.css.ts`

Change:
```ts
export const moreSheet = style({
  background: vars.color.background,        // before
```
To:
```ts
export const moreSheet = style({
  background: vars.color.cardBackground,    // after: matches DrawerNav surface
```

### T2 — Swap nav (bottom bar) background to cardBackground (5 min)

**File**: `web-app/src/components/layout/BottomNav.css.ts`

Change:
```ts
export const nav = style({
  background: vars.color.background,        // before
```
To:
```ts
export const nav = style({
  background: vars.color.cardBackground,    // after: lifts bar above page content
```

### T3 — Fix notificationBadge ring shadow to match new surface (5 min)

**File**: `web-app/src/components/layout/BottomNav.css.ts`

The badge ring uses `vars.color.background` as a cutout ring to separate the badge
from the bell icon. After T2 the nav surface is `cardBackground`, so the ring should
match:

Change:
```ts
export const notificationBadge = style({
  boxShadow: `0 0 0 2px ${vars.color.background}`,    // before
```
To:
```ts
export const notificationBadge = style({
  boxShadow: `0 0 0 2px ${vars.color.cardBackground}`,  // after: ring matches new nav surface
```

### T4 — Manual visual verification across themes (15 min)

Build and open a manual dev instance (per CLAUDE.md recipe):
```bash
mkdir -p ~/.stapler-squad/manual-builds/manual-1
go build -o ~/.stapler-squad/manual-builds/manual-1/stapler-squad .
PORT=62871 STAPLER_SQUAD_INSTANCE=manual-coloring-fix \
  STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-coloring \
  ~/.stapler-squad/manual-builds/manual-1/stapler-squad --tmux-keep-server &
```

Open `http://localhost:62871` in a browser resized to mobile width (<900 px).
Verify the More sheet and bottom nav are visually elevated above the page content
in all six themes: light, dark, matrix, cyberpunk77, grimdark, clean.

### T5 — Run Jest unit tests (5 min)

```bash
cd web-app && bunx jest src/components/layout/__tests__/BottomNav.test.tsx \
  src/styles/__tests__/overlayContrastTokens.test.ts --no-coverage
```

Both must pass green. No test changes expected.

## Adversarial Review

**Q: Does using cardBackground on the bottom nav cause the page content to look
the wrong color when scrolled beneath it?**
A: No. The nav bar has `position: fixed` and the page scrolls independently.
The color of the fixed bar has no visual relationship to what scrolls under it.

**Q: Does this break light theme, where background=#ffffff and cardBackground=#f9f9f9?**
A: The difference is subtle (6/255) but the DrawerNav already uses cardBackground
in light mode — this brings the mobile nav into parity. The 6/255 delta is enough
to separate the bar from white page content.

**Q: Does the notificationBadge ring fix risk any WCAG issues?**
A: The ring is a cosmetic separator (3px outline), not text. Its color is the nav
surface color. WCAG 1.4.11 (non-text contrast) requires 3:1 between UI components and
their adjacent colors; the badge itself (textMuted bg with onErrorFill for attention)
already passes. The ring is structural, not informational.

**Q: Are there other uses of `vars.color.background` in BottomNav.css.ts that need
fixing?**
A: The `moreBackdrop` uses `background: "transparent"` — correct (the backdrop is
invisible by design; it only captures clicks). The `navItem` and `newSessionButton`
use `background: "transparent"` — correct (they inherit the nav surface). No other
background references need changing.

## Amendment (implementation)

- **Missed root cause.** The grey boxes in the screenshot are `<button>`s using `moreSheetItem`, which did not reset native button chrome. Fixed in `moreSheetItem`; `moreSheetSignOut` keeps only its own rules.
- **Contrast.** On `cardBackground`, plain `primary` text is 4.32:1 (light), 3.48 (cyberpunk77), 3.28 (clean). Active labels and "New" now use 75% `primary` / 25% `textPrimary` (computed minimum 4.68:1).
- **Test.** `tests/e2e/bottom-nav-more-sheet.spec.ts` guards the button reset.
