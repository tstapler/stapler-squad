import type { MouseEvent, PointerEvent } from "react";

/** Finger travel beyond this is a swipe, not a tap. */
const TAP_SLOP_PX = 10;

/**
 * Handlers for a soft key: it fires when the press lifts where it began, so swiping across keys (or scrolling them)
 * sends nothing into the live session. pointerdown is still cancelled, which keeps the on-screen keyboard open.
 */
export function tapKey(action: () => void) {
  return {
    onPointerDown: (e: PointerEvent<HTMLElement>) => {
      e.preventDefault();
      e.currentTarget.dataset.press = `${e.clientX},${e.clientY}`;
    },
    onPointerCancel: (e: PointerEvent<HTMLElement>) => {
      delete e.currentTarget.dataset.press;
    },
    // A mouse released elsewhere never reports back; touch is captured, so it only leaves after pointerup.
    onPointerLeave: (e: PointerEvent<HTMLElement>) => {
      delete e.currentTarget.dataset.press;
    },
    // Keyboard and switch access click without a pointer (detail 0); a tap's own click has detail 1.
    onClick: (e: MouseEvent<HTMLElement>) => {
      if (e.detail === 0) action();
    },
    onPointerUp: (e: PointerEvent<HTMLElement>) => {
      const press = e.currentTarget.dataset.press;
      if (press === undefined) return;
      delete e.currentTarget.dataset.press;
      const [x, y] = press.split(",").map(Number);
      if (Math.hypot(e.clientX - x, e.clientY - y) > TAP_SLOP_PX) return;
      action();
    },
  };
}
