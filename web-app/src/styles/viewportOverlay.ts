// Shared geometry for every full-screen overlay (modal, dialog, drawer, sheet backdrop). A bare `inset: 0` fills the
// layout viewport, which Android keeps full height behind the soft keyboard, so a centered panel lands under it.
// ViewportProvider publishes the zoom-safe visible area as --vv-top / --vv-height; both fall back to the full screen.
export const VV_TOP = "var(--vv-top, 0px)";
export const VV_HEIGHT = "var(--vv-height, 100dvh)";

/** Bottom safe-area inset for a panel docked at the screen's bottom edge. ViewportProvider zeroes it while the soft keyboard is
 * open: the keyboard covers the home-indicator area, yet Chrome can keep reporting the inset, which left a dead band above it. */
export const SAFE_BOTTOM = "var(--safe-area-bottom, 0px)";

/** `position: fixed` frame pinned to the visible area; spread into an overlay style in place of `inset: 0`. */
export const viewportOverlay = {
  position: "fixed",
  top: VV_TOP,
  left: 0,
  right: 0,
  height: VV_HEIGHT,
} as const;

/** A max-height for a panel inside a viewportOverlay: the visible height minus a breathing gap. */
export const visibleMaxHeight = (gap = "1rem"): string => `calc(${VV_HEIGHT} - ${gap})`;

/** `pct` percent of the visible height, for a panel's max-height or an overlay's padding (replaces `NNvh`). */
export const visibleVh = (pct: number): string => `calc(${VV_HEIGHT} * ${pct / 100})`;
