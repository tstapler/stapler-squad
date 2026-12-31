"use client";

import { useSyncExternalStore } from "react";
import { PWA_INSTALL_PROMPT_FLAG, preloadFlagValue } from "@/lib/features/flagStore";

const DISMISSED_KEY = "ssq:pwa:install-dismissed";

/** Chromium only; not in TypeScript's DOM lib. */
interface BeforeInstallPromptEvent extends Event {
  prompt(): Promise<unknown>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

export interface InstallState {
  /** The browser handed us an install prompt (Chromium only). */
  canPrompt: boolean;
  isIos: boolean;
  /** Already running as an installed app. */
  standalone: boolean;
  dismissed: boolean;
}

const SERVER_STATE: InstallState = { canPrompt: false, isIos: false, standalone: false, dismissed: false };

let deferred: BeforeInstallPromptEvent | null = null;
let installed = false;
let state: InstallState | null = null;
const listeners = new Set<() => void>();

function readDismissed(): boolean {
  try {
    return localStorage.getItem(DISMISSED_KEY) === "1";
  } catch {
    return false;
  }
}

/** iPadOS reports a Mac user agent; only the touch support tells them apart. */
function isIosDevice(): boolean {
  return /iPad|iPhone|iPod/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
}

function isStandalone(): boolean {
  const iosStandalone = (navigator as Navigator & { standalone?: boolean }).standalone === true;
  return iosStandalone || window.matchMedia?.("(display-mode: standalone)").matches === true;
}

function read(): InstallState {
  return {
    canPrompt: deferred !== null && !installed,
    isIos: isIosDevice(),
    standalone: installed || isStandalone(),
    dismissed: readDismissed(),
  };
}

function emit(): void {
  state = read();
  for (const l of [...listeners]) l();
}

// The event fires once, often before any component mounts, so listen from module load.
if (typeof window !== "undefined") {
  window.addEventListener("beforeinstallprompt", (e) => {
    // With the flag off the browser's own install banner must behave as before.
    if (preloadFlagValue(PWA_INSTALL_PROMPT_FLAG)) e.preventDefault();
    deferred = e as BeforeInstallPromptEvent;
    emit();
  });
  window.addEventListener("appinstalled", () => {
    installed = true;
    deferred = null;
    emit();
  });
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export async function promptInstall(): Promise<void> {
  const event = deferred;
  if (!event) return;
  try {
    await event.prompt();
    await event.userChoice;
  } catch (err) {
    console.warn("Install prompt failed:", err);
  }
  // A prompt event can be used only once.
  deferred = null;
  emit();
}

export function dismissInstall(): void {
  try {
    localStorage.setItem(DISMISSED_KEY, "1");
  } catch {
    // privacy mode: the card returns on the next load
  }
  state = { ...(state ?? read()), dismissed: true };
  for (const l of [...listeners]) l();
}

export function useInstallState(): InstallState {
  return useSyncExternalStore(
    subscribe,
    () => (state ??= read()),
    () => SERVER_STATE,
  );
}

export function resetInstallStateForTest(): void {
  deferred = null;
  installed = false;
  state = null;
}
