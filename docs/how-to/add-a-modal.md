# Add a modal, dialog, drawer or sheet

Every full-screen overlay follows the visible area, so it stays above the Android soft keyboard instead of sitting in a
dead band (the review-queue detail bug, PR #2118).

## Rules

1. Spread `viewportOverlay` from `@/styles/viewportOverlay` into the overlay or backdrop style. Never write
   `position: "fixed"` with `inset: 0` (or four zero sides) yourself. `viewportOverlay` pins the frame to
   `--vv-top` / `--vv-height`, which `ViewportProvider` publishes from `visualViewport` and which fall back to the
   full screen. Pinch zoom is ignored, so a zoomed page does not shrink the overlay.
2. Bound the panel with `visibleVh(n)` (n percent of the visible height) instead of `nvh`, and let the panel body scroll.
   A `maxHeight` in `vh` is taller than the visible area while the keyboard is open, so the top of the panel is cut off.
3. A panel centered with `top: 50%` and a transform uses `calc(var(--vv-top, 0px) + var(--vv-height, 100dvh) / 2)` for
   `top` (see `components/ui/Modal.css.ts`). A bottom sheet or drawer that anchors to the bottom edge uses
   `bottom: var(--keyboard-height, 0px)`.
4. Put the primary action where the user can reach it: inside the panel's scroll area or a footer, never beyond it.

```ts
import { viewportOverlay, visibleVh } from "@/styles/viewportOverlay";

export const overlay = style({ ...viewportOverlay, display: "flex", alignItems: "center", justifyContent: "center" });
export const panel = style({ maxHeight: visibleVh(80), overflowY: "auto" });
```

Which variables: `--vv-top` / `--vv-height` size and place an overlay frame (zoom-safe). `--keyboard-height` is the gap
below the visual viewport and anchors something to the bottom edge. `--viewport-height` is the raw visual height for
in-page layout; do not use it for overlays.

Known limit: while pinch-zoomed, the frame is the whole layout viewport, so an iOS input auto-zoom with the keyboard open
is not tracked (device checklist).

## Guard

`web-app/src/styles/__tests__/viewportOverlay.test.ts` fails on any `*.css.ts` block that is `position: "fixed"` with
`inset: 0` or four zero sides. A justified exception (a scrim that never holds an input and must cover the keyboard area)
goes in that test's `ALLOWLIST` with a one-line reason.

## Verify

`tests/e2e/modal-mobile-viewport.spec.ts` opens one overlay of each pattern at 390x844 and 320x568, light and dark,
emulates the keyboard (and an iOS-style pan) through `visualViewport`, and asserts the real element boxes. Add a pattern
entry there when you add a new kind of overlay. Real IME behaviour stays on the owner device checklist.
