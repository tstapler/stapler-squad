/**
 * The y coordinate (px) of the bottom edge of the session tab row, or null when
 * no session page is mounted. The session layout publishes it; the mobile toast
 * deck docks directly below it (ADR-009) and falls back to the bottom dock
 * when it is null. Mirrored to `--mobile-stack-top-offset` for CSS.
 */
let topOffsetPx: number | null = null;
const listeners = new Set<() => void>();

export function setStackTopOffset(px: number | null): void {
  if (px === topOffsetPx) return;
  topOffsetPx = px;
  if (typeof document !== "undefined") {
    document.documentElement.style.setProperty("--mobile-stack-top-offset", `${px ?? 0}px`);
  }
  listeners.forEach((l) => l());
}

export function getStackTopOffset(): number | null {
  return topOffsetPx;
}

export function subscribeStackTopOffset(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/**
 * Bottom edge (px) of the terminal's own toolbar, or null when none is visible.
 * The phone deck docks here, over the terminal output, so it never covers the
 * toolbar controls. Only the CSS variable is needed: the deck's presence is
 * still decided by `getStackTopOffset`.
 *
 * Several terminals can be mounted at once, so the last non-null publisher owns
 * the value and only the owner may clear it: a hidden instance unmounting or
 * measuring 0 must not blank the visible one's anchor.
 */
let deckOwner: symbol | null = null;
let deckPx: number | null = null;

export function setDeckTopOffset(px: number | null, owner?: symbol): void {
  if (typeof document === "undefined") return;
  if (px === null) {
    if (owner !== undefined && owner !== deckOwner) return;
    deckOwner = null;
    deckPx = null;
    document.documentElement.style.removeProperty("--mobile-deck-top-offset");
    return;
  }
  if (owner !== undefined) deckOwner = owner;
  if (px === deckPx) return;
  deckPx = px;
  document.documentElement.style.setProperty("--mobile-deck-top-offset", `${px}px`);
}

/**
 * Height (px) of the phone queue action tray, published by `usePublishTrayHeight` as `--queue-tray-height`
 * (0 when no tray is mounted). The deck reads it to dock above the tray instead of over Approve/Deny.
 */
const trayListeners = new Set<() => void>();

export function getQueueTrayHeight(): number {
  if (typeof document === "undefined") return 0;
  return Number.parseFloat(document.documentElement.style.getPropertyValue("--queue-tray-height")) || 0;
}

export function notifyQueueTrayHeightChanged(): void {
  trayListeners.forEach((l) => l());
}

export function subscribeQueueTrayHeight(listener: () => void): () => void {
  trayListeners.add(listener);
  return () => trayListeners.delete(listener);
}

/**
 * The strip the detail's action tray reserves for the phone deck. Rendering the deck inside it (a portal) makes
 * "never over the terminal, soft keys or tray controls" structural: the tray's own flow places it, so no offset
 * has to guess where the soft-key row or the buttons are.
 */
let traySlot: HTMLElement | null = null;
const traySlotListeners = new Set<() => void>();

export function setQueueTraySlot(el: HTMLElement | null): void {
  if (el === traySlot) return;
  traySlot = el;
  traySlotListeners.forEach((l) => l());
}

export function getQueueTraySlot(): HTMLElement | null {
  return traySlot;
}

export function subscribeQueueTraySlot(listener: () => void): () => void {
  traySlotListeners.add(listener);
  return () => traySlotListeners.delete(listener);
}
