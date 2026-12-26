import { useCallback, useContext, useEffect } from "react";
import { AnalyticsContext } from "@/lib/contexts/AnalyticsContext";
import { selectToReady, type SelectionOrigin } from "@/lib/telemetry/selectToReady";

/** Routes select-to-ready beacons through the page's analytics and returns the selection stamper. */
export function useSelectTiming(): (sessionId: string, origin: SelectionOrigin) => void {
  const track = useContext(AnalyticsContext)?.track; // optional: telemetry must not require the provider
  useEffect(() => {
    if (!track) return;
    selectToReady.setSink(track);
    return () => selectToReady.setSink(null);
  }, [track]);
  return useCallback((sessionId, origin) => selectToReady.begin(sessionId, origin), []);
}
