/**
 * Off switch for the window-level single-character shortcuts `]`, `[` and `?` (WCAG 2.1.4).
 * Window key handlers read getSingleCharEnabled() at keypress time; registry users take the hook.
 */

import { useSyncExternalStore } from "react";

export const SINGLE_CHAR_STORAGE_KEY = "ssq.singleCharShortcuts";
export const SINGLE_CHAR_CONFIG_EVENT = "ssq:single-char-shortcuts-changed";

/** Holds the choice for this page only when storage refuses the write. */
let unsaved: boolean | null = null;

/** On unless the user turned it off, including when storage is unreadable. */
export function getSingleCharEnabled(): boolean {
  if (unsaved !== null) return unsaved;
  try {
    return localStorage.getItem(SINGLE_CHAR_STORAGE_KEY) !== "false";
  } catch {
    return true;
  }
}

export function setSingleCharEnabled(enabled: boolean): void {
  try {
    localStorage.setItem(SINGLE_CHAR_STORAGE_KEY, String(enabled));
    unsaved = null;
  } catch {
    unsaved = enabled;
  }
  window.dispatchEvent(new Event(SINGLE_CHAR_CONFIG_EVENT));
}

function subscribe(onChange: () => void): () => void {
  window.addEventListener(SINGLE_CHAR_CONFIG_EVENT, onChange);
  window.addEventListener("storage", onChange); // toggled in another tab
  return () => {
    window.removeEventListener(SINGLE_CHAR_CONFIG_EVENT, onChange);
    window.removeEventListener("storage", onChange);
  };
}

export function useSingleCharEnabled(): boolean {
  return useSyncExternalStore(subscribe, getSingleCharEnabled, () => true);
}
