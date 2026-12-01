"use client";
// +feature: auth:session-expired-overlay

import { Component, lazy, Suspense, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { onSessionExpired } from "@/lib/auth/authEvents";
import { useAuth } from "@/lib/contexts/AuthContext";
import { lockPage, unlockPage } from "./pageInert";
import { SessionEndedFallback } from "./SessionEndedFallback";

const loadDialog = () => import("./SessionExpiredDialog").then((m) => ({ default: m.SessionExpiredDialog }));
// Plain React.lazy, not lazyComponent: stale-chunk recovery would reload the page or hang, dropping drafts.
const SessionExpiredDialog = lazy(loadDialog);

/** Fetches the dialog chunk ahead of an expiry; a failure here is retried (and handled) when the dialog is needed. */
function prefetchDialog(): void {
  void loadDialog().catch(() => undefined);
}

/** Swaps in the non-lazy bar if the dialog chunk fails, and gives the user their page back. */
class DialogBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch() {
    unlockPage();
  }
  render() {
    return this.state.failed ? <SessionEndedFallback /> : this.props.children;
  }
}

/**
 * Registers the session-expired handler at first paint, so a 401 never falls back to a hard redirect,
 * and loads the dialog only when the session actually ends. The page goes inert in the handler itself,
 * so there is no interactive gap while the dialog chunk loads.
 */
export function SessionExpiredOverlay() {
  const { authenticated, expiresInSeconds } = useAuth();
  const [openedFrom, setOpenedFrom] = useState<{ element: HTMLElement | null } | null>(null);
  const expires = authenticated && expiresInSeconds !== undefined;

  useEffect(
    () =>
      onSessionExpired(() => {
        lockPage();
        setOpenedFrom((prev) => prev ?? { element: document.activeElement instanceof HTMLElement ? document.activeElement : null });
      }),
    [],
  );

  // A session that will end: fetch now. Any signed-in page: fetch once the browser is idle.
  useEffect(() => {
    if (expires) prefetchDialog();
  }, [expires]);
  useEffect(() => {
    if (!authenticated) return undefined;
    if (typeof window.requestIdleCallback === "function") {
      const id = window.requestIdleCallback(prefetchDialog);
      return () => window.cancelIdleCallback(id);
    }
    const timer = setTimeout(prefetchDialog, 2000);
    return () => clearTimeout(timer);
  }, [authenticated]);

  if (!openedFrom) return null;
  return (
    <DialogBoundary>
      <Suspense fallback={<SessionEndedFallback />}>
        <SessionExpiredDialog openedFrom={openedFrom.element} />
      </Suspense>
    </DialogBoundary>
  );
}
