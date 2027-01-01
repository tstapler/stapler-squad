// In the initial bundle because `beforeinstallprompt` can fire before any component mounts; keep it small.
// Everything that only the install card needs lives in useInstallState.ts, which loads with the card.
import { PWA_INSTALL_PROMPT_FLAG, preloadFlagValue } from "@/lib/features/flagStore";

/** Chromium only; not in TypeScript's DOM lib. */
export interface BeforeInstallPromptEvent extends Event {
  prompt(): Promise<unknown>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

export const installPrompt = {
  deferred: null as BeforeInstallPromptEvent | null,
  installed: false,
  dismissed: false,
  /** Bumped on every change, so snapshots know when to recompute. */
  revision: 0,
};
const listeners = new Set<() => void>();

export function notifyInstallListeners(): void {
  installPrompt.revision++;
  for (const l of [...listeners]) l();
}

export function subscribeInstallPrompt(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

if (typeof window !== "undefined") {
  window.addEventListener("beforeinstallprompt", (e) => {
    // With the flag off the browser's own install banner must behave as before.
    if (preloadFlagValue(PWA_INSTALL_PROMPT_FLAG)) e.preventDefault();
    installPrompt.deferred = e as BeforeInstallPromptEvent;
    notifyInstallListeners();
  });
  window.addEventListener("appinstalled", () => {
    installPrompt.installed = true;
    installPrompt.deferred = null;
    notifyInstallListeners();
  });
}

export function resetInstallStateForTest(): void {
  installPrompt.deferred = null;
  installPrompt.installed = false;
  installPrompt.dismissed = false;
  installPrompt.revision++;
}
