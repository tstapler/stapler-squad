"use client";
// +feature: auth:session-expired-overlay

import { lazy, Suspense, useEffect, useState } from "react";
import type { ComponentType } from "react";
import { onSessionExpired } from "@/lib/auth/authEvents";
import { useAuth } from "@/lib/contexts/AuthContext";
import { lockPage, unlockPage } from "./pageInert";
import { SessionEndedFallback } from "./SessionEndedFallback";

type DialogModule = { default: ComponentType<{ openedFrom: HTMLElement | null }> };
const loadDialog = (): Promise<DialogModule> => import("./SessionExpiredDialog").then((m) => ({ default: m.SessionExpiredDialog }));

// Plain React.lazy, not lazyComponent: its stale-chunk recovery would reload the page or hang, dropping drafts.
// A failed chunk hands the page back and resolves to the fallback bar instead of throwing into the app-wide boundary.
const SessionExpiredDialog = lazy(() =>
  loadDialog().catch((err: unknown) => {
    console.error("session dialog chunk failed", err);
    unlockPage();
    return { default: SessionEndedFallback };
  }),
);

/**
 * Registers the session-expired handler at first paint, so a 401 never falls back to a hard redirect,
 * and loads the dialog only when the session actually ends. The page goes inert in the handler itself,
 * so there is no interactive gap while the dialog chunk loads.
 */
export function SessionExpiredOverlay() {
  const { authEnabled, expiresInSeconds } = useAuth();
  const [openedFrom, setOpenedFrom] = useState<{ element: HTMLElement | null } | null>(null);
  const expires = expiresInSeconds !== undefined;

  useEffect(
    () =>
      onSessionExpired(() => {
        // Relies on the dialog's later handler registration replacing this one ("last registration wins").
        lockPage();
        setOpenedFrom((prev) => prev ?? { element: document.activeElement instanceof HTMLElement ? document.activeElement : null });
      }),
    [],
  );

  // Fetch the dialog ahead of an expiry: at once when the session is known to end, else shortly after sign-in settles.
  useEffect(() => {
    if (!authEnabled) return undefined;
    const timer = setTimeout(() => void loadDialog().catch(() => undefined), expires ? 0 : 2000);
    return () => clearTimeout(timer);
  }, [authEnabled, expires]);

  if (!openedFrom) return null;
  return (
    <Suspense fallback={<SessionEndedFallback />}>
      <SessionExpiredDialog openedFrom={openedFrom.element} />
    </Suspense>
  );
}
