/**
 * The single owner of the terminal selection popover.
 *
 * Every pooled terminal stays mounted while hidden, so per-terminal popover state leaked one
 * floating button per terminal. Here at most one terminal owns the popover: `claim` by another
 * owner replaces it, and one set of document listeners (installed only while a popover is up)
 * dismisses it on Escape, an outside pointerdown, scroll, width-changing resize and window blur.
 * F6 moves keyboard focus into the toolbar.
 */
import { useCallback, useEffect, useRef, useSyncExternalStore } from "react";

export interface PopoverAnchor {
  text: string;
  left: number;
  top: number;
  /** The terminal's element; only scrolls that move it (or happen inside it) dismiss the popover. */
  scope?: Element | null;
}

export const POPOVER_ATTR = "data-terminal-selection-popover";

interface Snapshot {
  owner: object | null;
  anchor: PopoverAnchor | null;
}

const EMPTY: Snapshot = { owner: null, anchor: null };
let snapshot: Snapshot = EMPTY;
const subscribers = new Set<() => void>();
let detach: (() => void) | null = null;
let returnFocusTo: HTMLElement | null = null;

function popoverEl(): HTMLElement | null {
  return document.querySelector<HTMLElement>(`[${POPOVER_ATTR}]`);
}

/** Keyboard entry point (F6): moves focus into the toolbar, remembering where to put it back. */
function focusPopover(): boolean {
  const el = popoverEl();
  const first = el?.querySelector<HTMLElement>("button");
  if (!el || !first) return false;
  if (!el.contains(document.activeElement)) returnFocusTo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  first.focus();
  return true;
}

function restoreFocus() {
  const target = returnFocusTo;
  returnFocusTo = null;
  if (target && target.isConnected && popoverEl()?.contains(document.activeElement)) target.focus();
}

function publish(next: Snapshot) {
  if (!next.owner) restoreFocus();
  snapshot = next;
  if (next.owner && !detach) detach = attachDismissListeners();
  if (!next.owner && detach) {
    detach();
    detach = null;
  }
  subscribers.forEach((notify) => notify());
}

export function claimPopover(owner: object, anchor: PopoverAnchor) {
  const cur = snapshot.anchor;
  // Drag-select fires this at ~60 Hz; an unchanged anchor must not re-render every popover subscriber.
  if (snapshot.owner === owner && cur && cur.text === anchor.text && cur.left === anchor.left && cur.top === anchor.top && cur.scope === anchor.scope) return;
  publish({ owner, anchor });
}

/** No-op unless `owner` currently holds the popover, so a stale owner cannot close another's. */
export function releasePopover(owner: object) {
  if (snapshot.owner === owner) publish(EMPTY);
}

export function dismissPopover() {
  if (snapshot.owner) publish(EMPTY);
}

function attachDismissListeners(): () => void {
  const insidePopover = (t: EventTarget | null) => t instanceof Element && t.closest(`[${POPOVER_ATTR}]`) !== null;
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") dismissPopover();
    else if (e.key === "F6" && focusPopover()) {
      // Stop the terminal's own key handler too, or the PTY (htop, mc) also receives F6.
      e.preventDefault();
      e.stopPropagation();
      e.stopImmediatePropagation();
    }
  };
  const onPointerDown = (e: Event) => insidePopover(e.target) || dismissPopover();
  const movesAnchor = (t: EventTarget | null) => {
    const scope = snapshot.anchor?.scope;
    if (!scope || !(t instanceof Node)) return true;
    return t === document || t.contains(scope) || scope.contains(t);
  };
  const onScroll = (e: Event) => insidePopover(e.target) || !movesAnchor(e.target) || dismissPopover();
  const onHide = () => dismissPopover();
  // Mobile fires height-only resizes for URL-bar collapse and the soft keyboard, right after a long-press selection.
  let lastWidth = window.innerWidth;
  const onResize = () => {
    if (window.innerWidth === lastWidth) return;
    lastWidth = window.innerWidth;
    dismissPopover();
  };
  const onVisibility = () => document.visibilityState === "hidden" && dismissPopover();

  document.addEventListener("keydown", onKeyDown, true);
  document.addEventListener("pointerdown", onPointerDown, true);
  document.addEventListener("scroll", onScroll, true);
  document.addEventListener("visibilitychange", onVisibility);
  window.addEventListener("resize", onResize);
  window.addEventListener("blur", onHide);
  return () => {
    document.removeEventListener("keydown", onKeyDown, true);
    document.removeEventListener("pointerdown", onPointerDown, true);
    document.removeEventListener("scroll", onScroll, true);
    document.removeEventListener("visibilitychange", onVisibility);
    window.removeEventListener("resize", onResize);
    window.removeEventListener("blur", onHide);
  };
}

function subscribe(notify: () => void) {
  subscribers.add(notify);
  return () => void subscribers.delete(notify);
}

export interface PopoverOwner {
  show: (anchor: PopoverAnchor) => void;
  hide: () => void;
  /** Identity used to match the claim; render the popover only for this owner. */
  readonly key: object;
}

/** Owner handle for one terminal. Releases the claim on unmount. */
export function usePopoverOwner(): PopoverOwner {
  const ref = useRef<PopoverOwner | null>(null);
  if (!ref.current) {
    const key = {};
    ref.current = { key, show: (a) => claimPopover(key, a), hide: () => releasePopover(key) };
  }
  const owner = ref.current;
  useEffect(() => () => owner.hide(), [owner]);
  return owner;
}

/** The anchor to render for `owner`, or null when another terminal (or none) holds the popover. */
export function useOwnedAnchor(owner: PopoverOwner): PopoverAnchor | null {
  const get = useCallback(() => snapshot, []);
  const snap = useSyncExternalStore(subscribe, get, get);
  return snap.owner === owner.key ? snap.anchor : null;
}

/** Test seam: drop any claim and listeners. */
export function resetPopoverStoreForTests() {
  publish(EMPTY);
}
