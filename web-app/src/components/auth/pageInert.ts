const INERT_TARGETS = "header, main, nav";

let release: (() => void) | null = null;

/**
 * Marks the page chrome inert (the DOM stays, so drafts survive). Idempotent: the expiry handler locks
 * synchronously, and the dialog's own call then finds the page already locked.
 */
export function lockPage(): void {
  if (release) return;
  const marked = Array.from(document.querySelectorAll<HTMLElement>(INERT_TARGETS)).filter((el) => !el.hasAttribute("inert"));
  marked.forEach((el) => el.setAttribute("inert", ""));
  release = () => marked.forEach((el) => el.removeAttribute("inert"));
}

export function unlockPage(): void {
  release?.();
  release = null;
}
