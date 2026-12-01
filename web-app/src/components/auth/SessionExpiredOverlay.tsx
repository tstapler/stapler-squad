"use client";
// +feature: auth:session-expired-overlay

import { lazy, Suspense, useEffect, useState } from "react";
import { onSessionExpired } from "@/lib/auth/authEvents";
import { useAuth } from "@/lib/contexts/AuthContext";
import { lockPage, unlockPage } from "./pageInert";
import { SessionEndedFallback } from "./SessionEndedFallback";

const loadDialog = () => import("./SessionExpiredDialog").then((m) => ({ default: m.SessionExpiredDialog }));

/** Stands in for the dialog when its chunk cannot load: the page is handed back and one link leaves it. */
function ChunkFailed(_props: { openedFrom: HTMLElement | null }) {
  useEffect(unlockPage, []);
  return <SessionEndedFallback />;
}

// Plain React.lazy, not lazyComponent: its stale-chunk recovery would reload the page or hang, dropping drafts.
// The catch makes a failed chunk resolve to the fallback instead of throwing into the app-wide error boundary.
const SessionExpiredDialog = lazy(() => loadDialog().catch(() => ({ default: ChunkFailed })));

/**
 * Registers the session-expired handler at first paint, so a 401 never falls back to a hard redirect,
 * and loads the dialog only when the session actually ends. The page goes inert in the handler itself,
 * so there is no interactive gap while the dialog chunk loads.
 */
export function SessionExpiredOverlay() {
  const { authenticated, expiresInSeconds } = useAuth();
  const [openedFrom, setOpenedFrom] = useState<{ element: HTMLElement | null } | null>(null);
  const expires = expiresInSeconds !== undefined;

  useEffect(
    () =>
      onSessionExpired(() => {
        lockPage();
        setOpenedFrom((prev) => prev ?? { element: document.activeElement instanceof HTMLElement ? document.activeElement : null });
      }),
    [],
  );

  // Fetch the dialog ahead of an expiry: at once when the session is known to end, else shortly after sign-in settles.
  useEffect(() => {
    if (!authenticated) return undefined;
    const prefetch = () => void loadDialog().catch(() => undefined);
    if (expires) {
      prefetch();
      return undefined;
    }
    const timer = setTimeout(prefetch, 2000);
    return () => clearTimeout(timer);
  }, [authenticated, expires]);

  if (!openedFrom) return null;
  return (
    <Suspense fallback={<SessionEndedFallback />}>
      <SessionExpiredDialog openedFrom={openedFrom.element} />
    </Suspense>
  );
}
