import { useEffect, useRef, useState } from "react";
import { titleWithCount } from "@/lib/utils/attentionIndicator";
import { subscribeAnnouncements } from "./announce";
import { ANNOUNCE_CLEAR_MS, ANNOUNCE_DELAY_MS } from "./policy";
import { usePathnameChange } from "./usePathnameChange";

const VISUALLY_HIDDEN = {
  position: "absolute",
  width: 1,
  height: 1,
  margin: -1,
  padding: 0,
  border: 0,
  overflow: "hidden",
  clip: "rect(0 0 0 0)",
  whiteSpace: "nowrap",
} as const;

/** Polite live region that speaks `document.title` (minus the attention-count prefix, which would be read as a bare number) after each pathname change (Next's own announcer is assertive; ADR-001). */
export function RouteAnnouncer() {
  const [message, setMessage] = useState("");
  const [generation, setGeneration] = useState(0);
  // null means "speak document.title" (a pathname change); a string is an imperative announce().
  const pending = useRef<string | null>(null);
  const pathnameChangedThisTick = useRef(false);

  const queue = (text: string | null) => {
    // Clear now and set later in a separate task, so an identical message still counts as a change.
    pending.current = text;
    setMessage("");
    setGeneration((value) => value + 1);
  };

  usePathnameChange(() => {
    pathnameChangedThisTick.current = true;
    setTimeout(() => {
      pathnameChangedThisTick.current = false;
    }, 0);
    queue(null);
  });

  useEffect(
    () =>
      subscribeAnnouncements((text) => {
        // The pathname announcement wins a same-tick conflict, in either order.
        if (pathnameChangedThisTick.current) return;
        queue(text);
      }),
    [],
  );

  useEffect(() => {
    if (generation === 0) return;
    const announce = setTimeout(() => setMessage(pending.current ?? titleWithCount(document.title, 0)), ANNOUNCE_DELAY_MS);
    const clear = setTimeout(() => setMessage(""), ANNOUNCE_DELAY_MS + ANNOUNCE_CLEAR_MS);
    return () => {
      clearTimeout(announce);
      clearTimeout(clear);
    };
  }, [generation]);

  return (
    <div role="status" aria-live="polite" aria-atomic="true" data-testid="route-announcer" style={VISUALLY_HIDDEN}>
      {message}
    </div>
  );
}
