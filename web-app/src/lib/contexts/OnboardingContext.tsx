"use client";

import { createContext, useContext, useState, type ReactNode } from "react";
import { useOnboarding } from "@/components/onboarding/useOnboarding";
import { lazyComponent } from "@/lib/lazy";
import { ErrorBoundary } from "@/components/ui/ErrorBoundary";

// First-visit only, so kept out of the initial chunk.
const OnboardingModal = lazyComponent(() =>
  import("@/components/onboarding/OnboardingModal").then((m) => ({ default: m.OnboardingModal })),
);

interface OnboardingContextValue {
  triggerOnboarding: () => void;
}

const OnboardingContext = createContext<OnboardingContextValue | null>(null);

export function useOnboardingContext(): OnboardingContextValue {
  const context = useContext(OnboardingContext);
  if (!context) {
    throw new Error("useOnboardingContext must be used within an OnboardingProvider");
  }
  return context;
}

interface OnboardingProviderProps {
  children: ReactNode;
}

export function OnboardingProvider({ children }: OnboardingProviderProps) {
  const { showOnboarding, setOnboardingComplete, resetOnboarding } = useOnboarding();
  // Stays mounted after the first open, so the tour keeps its step on reopen.
  const [opened, setOpened] = useState(showOnboarding);
  if (showOnboarding && !opened) setOpened(true);

  const value: OnboardingContextValue = {
    triggerOnboarding: resetOnboarding,
  };

  return (
    <OnboardingContext.Provider value={value}>
      {/* A tour that fails to load must not take the app down; a null fallback would be ignored. */}
      {opened && (
        <ErrorBoundary fallback={<></>}>
          <OnboardingModal isOpen={showOnboarding} onClose={setOnboardingComplete} />
        </ErrorBoundary>
      )}
      {children}
    </OnboardingContext.Provider>
  );
}
