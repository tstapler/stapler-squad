"use client";

import { usePersistedViewState } from "@/lib/hooks/usePersistedViewState";
import type { DiffViewMode } from "@/components/shared/DiffRenderer";

export const SIDEBAR_MIN = 160;
export const SIDEBAR_MAX = 560;
export const SIDEBAR_DEFAULT = 260;

export const clampSidebarWidth = (w: number) => Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_MIN, Math.round(w)));

const isBool = (v: unknown) => typeof v === "boolean";

/** Persisted (localStorage) display preferences for the session Diff tab. */
const FIELDS = {
  viewMode: {
    key: "ssq.diff.viewMode",
    defaultValue: "unified" as DiffViewMode,
    isValid: (v: unknown) => v === "unified" || v === "split",
  },
  wrap: { key: "ssq.diff.wrap", defaultValue: true, isValid: isBool },
  sidebarOpen: { key: "ssq.diff.sidebarOpen", defaultValue: true, isValid: isBool },
  sidebarWidth: {
    key: "ssq.diff.sidebarWidth",
    defaultValue: SIDEBAR_DEFAULT,
    isValid: (v: unknown) => typeof v === "number" && Number.isFinite(v),
    deserialize: (raw: unknown) => clampSidebarWidth(Number(raw)),
  },
  ignoreWhitespace: { key: "ssq.diff.ignoreWhitespace", defaultValue: false, isValid: isBool },
};

export function useDiffPrefs() {
  const { state, setters } = usePersistedViewState(FIELDS);
  return { prefs: state, set: setters };
}

export type DiffPrefs = ReturnType<typeof useDiffPrefs>["prefs"];
