"use client";
// +feature: auth:session-expired-overlay

import { useEffect, useState } from "react";
import { onSessionExpired } from "@/lib/auth/authEvents";
import { lazyComponent } from "@/lib/lazy";

const SessionExpiredDialog = lazyComponent(() => import("./SessionExpiredDialog").then((m) => ({ default: m.SessionExpiredDialog })));

/**
 * Registers the session-expired handler at first paint, so a 401 never falls back to a hard redirect,
 * and loads the dialog only when the session actually ends.
 */
export function SessionExpiredOverlay() {
  const [openedFrom, setOpenedFrom] = useState<{ element: HTMLElement | null } | null>(null);
  useEffect(
    () =>
      onSessionExpired(() => {
        setOpenedFrom((prev) => prev ?? { element: document.activeElement instanceof HTMLElement ? document.activeElement : null });
      }),
    [],
  );
  return openedFrom ? <SessionExpiredDialog openedFrom={openedFrom.element} /> : null;
}
