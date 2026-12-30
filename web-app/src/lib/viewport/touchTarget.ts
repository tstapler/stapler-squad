/** A thumb target in device-independent px; globals.css declares the same value as --min-touch-target. */
export const BASE_TOUCH_TARGET_PX = 44;

/**
 * CSS px that render BASE_TOUCH_TARGET_PX physically wide when the browser is zoomed out (Android Chrome page
 * zoom lays a 444px-wide screen out at 662px). Null when 44 CSS px is already right.
 */
export function zoomedTouchTargetPx(win: Window): number | null {
  if (!win.matchMedia?.('(pointer: coarse)').matches) return null;
  const { width, height } = win.screen;
  // iOS keeps screen.width at the portrait value in landscape, so pick the edge by orientation.
  // Ask the screen, not the viewport: a keyboard that resizes the layout viewport makes it wider than tall.
  const portrait = win.screen.orientation?.type.startsWith("portrait") ?? win.innerHeight >= win.innerWidth;
  const screenWidth = portrait ? Math.min(width, height) : Math.max(width, height);
  if (!screenWidth) return null;
  const zoomOut = Math.min(win.innerWidth / screenWidth, 2);
  return zoomOut > 1.05 ? Math.round(BASE_TOUCH_TARGET_PX * zoomOut) : null;
}
