let undo: (() => void) | undefined;

/**
 * Marks the page chrome inert (the DOM stays, so drafts survive). Idempotent: the expiry handler locks
 * synchronously, and the dialog's own call then finds the page already locked.
 */
export function lockPage(): void {
  if (undo) return;
  const marked = Array.from(document.querySelectorAll<HTMLElement>("header, main, nav")).filter((el) => !el.hasAttribute("inert"));
  marked.forEach((el) => el.setAttribute("inert", ""));
  undo = () => marked.forEach((el) => el.removeAttribute("inert"));
}

export function unlockPage(): void {
  undo?.();
  undo = undefined;
}
