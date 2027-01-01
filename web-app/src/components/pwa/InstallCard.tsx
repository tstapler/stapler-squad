"use client";

// +feature: ui:install-card

import { useFeatureFlags } from "@/lib/contexts/FeatureFlagsContext";
import { PWA_INSTALL_PROMPT_FLAG } from "@/lib/features/flagStore";
import { lazyComponent } from "@/lib/lazy";
// Side effect: the listener must be in place before the card's own chunk loads.
import "@/lib/pwa/installPrompt";

const InstallCardBody = lazyComponent(() => import("./InstallCardBody").then((m) => ({ default: m.InstallCardBody })));

/**
 * Offers to install the app: a button where the browser gives a prompt, written steps on iOS.
 * `dismissible={false}` is for push settings, where iOS cannot get notifications without installing.
 */
export function InstallCard({ dismissible = true }: { dismissible?: boolean }) {
  const { flags } = useFeatureFlags();
  return flags[PWA_INSTALL_PROMPT_FLAG] ? <InstallCardBody dismissible={dismissible} /> : null;
}
