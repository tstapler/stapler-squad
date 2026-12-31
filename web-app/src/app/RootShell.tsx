import { useEffect, type ReactNode, type RefObject } from "react";
import { ErrorBoundary } from "@/components/ui/ErrorBoundary";
import { AuthProvider } from "@/lib/contexts/AuthContext";
import { ExpiryBanner } from "@/components/auth/LazyExpiryBanner";
import { OwnerSignInHost } from "@/components/auth/OwnerSignInHost";
import { SessionExpiredOverlay } from "@/components/auth/SessionExpiredOverlay";
import { Providers } from "./Providers";
import { NotificationPanel } from "@/components/ui/NotificationPanel";
import { TrayErrorBoundary } from "@/components/ui/TrayErrorBoundary";
import { TCCEnrichmentBanner } from "@/components/system/TCCEnrichmentBanner";
import { TmuxVersionMismatchBanner } from "@/components/system/TmuxVersionMismatchBanner";
import { ForkPressureStatusBanner } from "@/components/system/ForkPressureStatusBanner";
import { ViewportProvider } from "@/components/providers/ViewportProvider";
import { CockpitShell } from "@/components/layout/CockpitShell";
import { WindowsProvider } from "@/lib/window/WindowsProvider";
import { mainContent } from "./layout.css";

/**
 * Provider and chrome tree shared by every entry point (the Bun entry).
 * `mainRef` is the router build's focus target after navigation (see `useFocusOnNavigate`).
 */
export function RootShell({ children, mainRef }: { children: ReactNode; mainRef?: RefObject<HTMLElement | null> }) {
  useEffect(() => {
    void import("@/lib/terminal/seedServerScrollDefault").then((m) => m.seedServerScrollDefault());
  }, []);
  return (
    <ViewportProvider>
      <ErrorBoundary>
        <AuthProvider>
          <Providers>
            <CockpitShell>
              <WindowsProvider>
                <a href="#main-content" className="skip-link">Skip to main content</a>
                <main id="main-content" ref={mainRef} tabIndex={-1} className={mainContent}>
                  <ExpiryBanner />
                  <TCCEnrichmentBanner />
                  <TmuxVersionMismatchBanner />
                  <ForkPressureStatusBanner />
                  {children}
                </main>
                <SessionExpiredOverlay />
                <OwnerSignInHost />
                <TrayErrorBoundary>
                  <NotificationPanel />
                </TrayErrorBoundary>
              </WindowsProvider>
            </CockpitShell>
          </Providers>
        </AuthProvider>
      </ErrorBoundary>
    </ViewportProvider>
  );
}
