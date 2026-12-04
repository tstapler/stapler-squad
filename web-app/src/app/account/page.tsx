"use client";

import { useEffect } from "react";
import { usePageView } from "@/lib/analytics/usePageView";
import { useRouter } from "@/lib/nav";
import { useAuth } from "@/lib/contexts/AuthContext";
import { routes } from "@/lib/routes";
import { AccountPasskeys } from "./AccountPasskeys";
import * as s from "./account.css";

export default function AccountPage() {
  usePageView();
  const router = useRouter();
  const { authEnabled, authenticated, loading: authLoading, loadState: authLoadState, refresh: refreshAuth } = useAuth();

  useEffect(() => {
    if (!authLoading && authEnabled && !authenticated) {
      router.replace(routes.login);
    }
  }, [authLoading, authEnabled, authenticated, router]);

  if (authLoading) {
    return (
      <main id="main-content" className={s.page}>
        <p className={s.emptyState}>Loading…</p>
      </main>
    );
  }

  if (authLoadState === "error") {
    return (
      <main id="main-content" className={s.page}>
        <p className={s.emptyState} role="alert">Can&apos;t reach the sign-in status check.</p>
        <button onClick={() => void refreshAuth()} className="btn btn-primary">{/* analytics-exempt */}
          Retry
        </button>
      </main>
    );
  }

  return (
    <main id="main-content" className={s.page}>
      <AccountPasskeys />
    </main>
  );
}
