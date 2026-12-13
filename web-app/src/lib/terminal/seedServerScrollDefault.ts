import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { scrollSettings, parseOverride } from "./scrollOverride";

let fetched = false;

/** Test seam: lets each test run the seed as if on a fresh page load. */
export function resetServerScrollDefaultFetchedForTest(): void {
  fetched = false;
}

/**
 * Seeds scrollSettings with the system-wide scroll mode from config.json once per
 * page load, so it applies before the first scroll and survives localStorage clears.
 * RootShell loads this module with a dynamic import to keep it out of the entry chunk.
 */
export function seedServerScrollDefault(): void {
  if (fetched) return;
  fetched = true;
  const client = createClient(SessionService, getConnectTransport());
  // One-shot app-lifetime seed: must complete even if the shell remounts.
  // abort-signal-exempt
  client
    .getSessionDefaults({})
    .then((res) => scrollSettings.setServerDefault(parseOverride(res.defaults?.scrollMode)))
    .catch((err) => {
      fetched = false; // allow a later call to retry
      console.error("seedServerScrollDefault: failed to fetch scroll_mode:", err);
    });
}
