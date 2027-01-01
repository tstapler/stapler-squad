"use client";

import { useCallback } from "react";
import { useRouter } from "@/lib/nav";
import { getApiBaseUrl } from "@/lib/config";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { usePushClickHandoff, usePushResubscribe } from "@/lib/hooks/usePushNotifications";

/**
 * Mounted at the app root so a push click is routed from any page; the service
 * worker hands the click to whichever same-origin window it focuses.
 */
export function PushClickHandoff() {
  const router = useRouter();
  usePushResubscribe(getApiBaseUrl(), useFeatureFlag("push_subscription_checks"));
  usePushClickHandoff(useCallback((url: string) => router.push(url), [router]));
  return null;
}
