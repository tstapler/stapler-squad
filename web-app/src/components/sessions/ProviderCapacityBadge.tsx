"use client";

import { useEffect, useState } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";

/** Provider rate-limit state for a session; shows "not configured" when the provider has no credential. */
export function ProviderCapacityBadge({ sessionId }: { sessionId: string }) {
  const [state, setState] = useState<{ provider: string; notConfigured: boolean } | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.resolve()
      .then(() => createClient(SessionService, getConnectTransport()).getProviderLimits({ sessionId }))
      .then((resp) => {
        if (!cancelled && resp.limits) {
          setState({ provider: resp.limits.provider, notConfigured: resp.limits.notConfigured });
        }
      })
      .catch(() => {
        if (!cancelled) setState(null);
      });
    return () => {
      cancelled = true;
    };
  }, [sessionId]);

  if (!state?.notConfigured) return null;
  return (
    <span data-testid="provider-capacity-not-configured" title={`No credential found for ${state.provider}`}>
      {state.provider}: not configured
    </span>
  );
}
