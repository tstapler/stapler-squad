/**
 * Touch support for ghostty-web, which only listens to mouse events (and swallows touchend, so the browser
 * never synthesizes a click): tap opens the link menu, long-press then drag selects, long-press alone
 * selects the word, and a drag scrolls (replayed as wheel events, so ghostty's own wheel handling and the
 * mouse-tracking forwarder apply). Selection is driven by replaying mouse events at the canvas so ghostty's own
 * SelectionManager stays the single owner of selection state.
 */
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { ghosttyLinkSurface } from "./ghosttyLinkSurface";
import type { TerminalLinkSurface } from "./terminalLinkSurface";

export const LONG_PRESS_MS = 450;
export const TOUCH_SLOP_PX = 10;
const CONTEXT_MENU_SUPPRESS_MS = 800;

export interface GhosttyTouchOptions {
  onLink: (uri: string, x: number, y: number) => void;
  /** Resolves the link under a tap; defaults to the ghostty adapter. Tests and other renderers inject their own. */
  links?: TerminalLinkSurface;
  /** Called when a new touch begins, so the caller can dismiss a link menu (ghostty swallows touchend, so no mouse event does). */
  onGestureStart?: () => void;
  /** Long-press selection started or the finger moved while selecting (viewport coords); drives the loupe. */
  onSelectionMove?: (x: number, y: number) => void;
  /** The selecting gesture ended by release, cancel, blur, hide or dispose; the loupe must go away. */
  onSelectionEnd?: () => void;
}

export function attachGhosttyTouch(term: GhosttyWebTerminal, { onLink, links = ghosttyLinkSurface(term), onGestureStart, onSelectionMove, onSelectionEnd }: GhosttyTouchOptions): () => void {
  const el = term.element;
  if (!el) return () => {};

  let start: { x: number; y: number; at: number } | null = null;
  let lastY = 0;
  let moved = false;
  let selecting = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let suppressContextMenuUntil = 0;
  let disposed = false;
  let last = { x: 0, y: 0 };
  // Bumped by every gesture start; a link lookup that outlives its gesture (a new touch began, or we were disposed) is dropped.
  let gesture = 0;

  const canvas = () => el.querySelector("canvas");
  const mouse = (type: string, x: number, y: number) =>
    new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0, buttons: type === "mouseup" ? 0 : 1 });
  const replay = (type: string, x: number, y: number, target: EventTarget | null = canvas()) => target?.dispatchEvent(mouse(type, x, y));
  const reset = () => {
    clearTimeout(timer);
    start = null;
    moved = false;
    selecting = false;
  };

  // Ends a drag selection ghostty is still waiting to see finish: without the mouseup its SelectionManager keeps
  // isSelecting set and never emits the selection change that shows the Copy popover.
  const cancelSelection = () => {
    if (!selecting) return;
    selecting = false;
    replay("mouseup", last.x, last.y, document);
    onSelectionEnd?.();
  };
  const abort = () => {
    cancelSelection();
    reset();
  };

  const onTouchStart = (e: TouchEvent) => {
    cancelSelection();
    reset();
    gesture++;
    onGestureStart?.();
    if (e.touches.length !== 1 || e.target !== canvas()) return;
    const { clientX: x, clientY: y } = e.touches[0];
    start = { x, y, at: Date.now() };
    last = { x, y };
    lastY = y;
    timer = setTimeout(() => {
      selecting = true;
      suppressContextMenuUntil = Date.now() + CONTEXT_MENU_SUPPRESS_MS;
      navigator.vibrate?.(10);
      replay("mousedown", x, y);
      onSelectionMove?.(x, y);
    }, LONG_PRESS_MS);
  };

  const onTouchMove = (e: TouchEvent) => {
    const point = e.touches[0];
    if (!start || !point) return;
    const { clientX: x, clientY: y } = point;
    last = { x, y };
    if (Math.hypot(x - start.x, y - start.y) > TOUCH_SLOP_PX) {
      moved = true;
      if (!selecting) clearTimeout(timer);
    }
    if (selecting) {
      e.preventDefault();
      replay("mousemove", x, y);
      onSelectionMove?.(x, y);
      return;
    }
    if (!moved) return;
    e.preventDefault();
    // Finger down moves content down, which is a negative wheel delta.
    canvas()?.dispatchEvent(new WheelEvent("wheel", { bubbles: true, cancelable: true, deltaY: lastY - y, deltaMode: 0, clientX: x, clientY: y }));
    lastY = y;
  };

  const finish = (e: TouchEvent, cancelled: boolean) => {
    const s = start;
    const wasSelecting = selecting;
    const wasMoved = moved;
    const touch = e.changedTouches[0];
    reset();
    if (!s || !touch) return;
    if (wasSelecting) {
      replay("mouseup", touch.clientX, touch.clientY, document);
      onSelectionEnd?.();
      if (!cancelled && !wasMoved) replay("dblclick", s.x, s.y);
      return;
    }
    if (cancelled || wasMoved) return;
    if (term.hasSelection()) term.clearSelection();
    const mine = gesture;
    void links.linkAt(s.x, s.y).then((uri) => {
      if (uri && !disposed && mine === gesture) onLink(uri, s.x, s.y);
    });
  };
  const onTouchEnd = (e: TouchEvent) => finish(e, false);
  const onTouchCancel = (e: TouchEvent) => finish(e, true);

  // Android fires contextmenu after a long-press; the long-press already selected, so the menu would only cover it.
  const onContextMenu = (e: MouseEvent) => {
    if (!selecting && Date.now() > suppressContextMenuUntil) return;
    e.preventDefault();
    e.stopImmediatePropagation();
  };

  // A hidden pane or backgrounded tab may never deliver touchend/touchcancel.
  const onHidden = () => document.hidden && abort();
  document.addEventListener("visibilitychange", onHidden);
  window.addEventListener("blur", abort);

  el.addEventListener("touchstart", onTouchStart, { passive: true });
  el.addEventListener("touchmove", onTouchMove, { passive: false });
  el.addEventListener("touchend", onTouchEnd);
  el.addEventListener("touchcancel", onTouchCancel);
  el.addEventListener("contextmenu", onContextMenu, true);
  return () => {
    disposed = true;
    abort();
    document.removeEventListener("visibilitychange", onHidden);
    window.removeEventListener("blur", abort);
    el.removeEventListener("touchstart", onTouchStart);
    el.removeEventListener("touchmove", onTouchMove);
    el.removeEventListener("touchend", onTouchEnd);
    el.removeEventListener("touchcancel", onTouchCancel);
    el.removeEventListener("contextmenu", onContextMenu, true);
  };
}
