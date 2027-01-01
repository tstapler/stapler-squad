"use client";

import { useCallback } from "react";
import { useFeatureFlags } from "@/lib/contexts/FeatureFlagsContext";
import { ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE } from "@/lib/features/askOwner";
import { useFeatureFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import type { NavPage } from "@/lib/nav-pages";

/** The one answer to "does this page appear in navigation right now?" */
export function useNavPageFilter(): (page: NavPage) => boolean {
  const { flags } = useFeatureFlags();
  const needsYou = useFeatureFlagValue(ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE);
  return useCallback(
    (page: NavPage) => (!page.featureFlag || !!flags[page.featureFlag]) && !(needsYou && page.replacedByNeedsYou),
    [flags, needsYou],
  );
}
