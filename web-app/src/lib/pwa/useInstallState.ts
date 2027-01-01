"use client";

import { useSyncExternalStore } from "react";
import { installPrompt, notifyInstallListeners, subscribeInstallPrompt } from "./installPrompt";

const DISMISSED_KEY = "ssq:pwa:install-dismissed";

export interface InstallState {
  /** The browser handed us an install prompt (Chromium only). */
  canPrompt: boolean;
  isIos: boolean;
  /** Already running as an installed app. */
  standalone: boolean;
  dismissed: boolean;
}

const SERVER_STATE: InstallState = { canPrompt: false, isIos: false, standalone: false, dismissed: false };

let cached: { revision: number; state: InstallState } | null = null;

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
    canPrompt: installPrompt.deferred !== null && !installPrompt.installed,
    isIos: isIosDevice(),
    standalone: installPrompt.installed || isStandalone(),
    dismissed: installPrompt.dismissed || readDismissed(),
  };
}

function snapshot(): InstallState {
  if (cached?.revision !== installPrompt.revision) cached = { revision: installPrompt.revision, state: read() };
  return cached.state;
}

export async function promptInstall(): Promise<void> {
  const event = installPrompt.deferred;
  if (!event) return;
  try {
    await event.prompt();
    await event.userChoice;
  } catch (err) {
    console.warn("Install prompt failed:", err);
  }
  // A prompt event can be used only once.
  installPrompt.deferred = null;
  notifyInstallListeners();
}

export function dismissInstall(): void {
  installPrompt.dismissed = true;
  try {
    localStorage.setItem(DISMISSED_KEY, "1");
  } catch {
    // privacy mode: remembered for this page load only
  }
  notifyInstallListeners();
}

export function useInstallState(): InstallState {
  return useSyncExternalStore(subscribeInstallPrompt, snapshot, () => SERVER_STATE);
}
