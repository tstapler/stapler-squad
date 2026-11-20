"use client";

import { useEffect } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { scrollSettings, parseOverride } from "@/lib/terminal/scrollOverride";

let fetched = false;

/** Test seam: lets each test mount the hook as if on a fresh page load. */
export function resetServerScrollDefaultFetchedForTest(): void {
  fetched = false;
}

/**
 * Seeds scrollSettings with the system-wide scroll mode from config.json once per
 * page load, so it applies before the first scroll and survives localStorage clears.
 */
export function useServerScrollDefault(): void {
  useEffect(() => {
    if (fetched) return;
    fetched = true;
    const client = createClient(SessionService, getConnectTransport());
    // One-shot app-lifetime seed: must complete even if the shell remounts.
    // abort-signal-exempt
    const request = client.getSessionDefaults({});
    request
      .then((res) => scrollSettings.setServerDefault(parseOverride(res.defaults?.scrollMode)))
      .catch((err) => {
        fetched = false; // allow a later mount to retry
        console.error("useServerScrollDefault: failed to fetch scroll_mode:", err);
      });
  }, []);
}
