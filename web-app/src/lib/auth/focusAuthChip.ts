import { AUTH_CHIP_SELECTOR } from "./sessionDisplay";

/** Has a layout box: `display:none` (the header chip below 900px) leaves no client rects. */
function isRendered(el: HTMLElement): boolean {
  return el.getClientRects().length > 0 || el.offsetParent !== null;
}

/**
 * Moves focus to the first auth chip that is actually visible (header and drawer each render one), else to the
 * main region. Falls back when the chip refused focus, e.g. because it sits in an inert subtree.
 */
export function focusAuthChipOrMain(): void {
  const chip = Array.from(document.querySelectorAll<HTMLElement>(AUTH_CHIP_SELECTOR)).find(isRendered);
  chip?.focus();
  if (!chip || document.activeElement !== chip) document.getElementById("main-content")?.focus();
}
