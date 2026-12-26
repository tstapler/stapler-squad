"use client";

import { useRef, useState } from "react";
import { lazyComponent } from "@/lib/lazy";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import { visuallyHidden } from "@/styles/a11y.css";

const ExpiryBannerBody = lazyComponent(() => import("./ExpiryBanner").then((m) => ({ default: m.ExpiryBanner })));

/**
 * First-paint gate for the expiry banner. The live region stays here, present from the start, so the first
 * announcement is spoken; the banner code loads at the first warning and then stays mounted to announce an extension.
 */
export function ExpiryBanner() {
  const { warning } = useSessionClockValue();
  const [announcement, setAnnouncement] = useState("");
  const armed = useRef(false);
  if (warning !== "none") armed.current = true;
  return (
    <>
      <div className={visuallyHidden} role="status" aria-live="polite" aria-atomic="true" data-testid="expiry-announcer">
        {announcement}
      </div>
      {armed.current && <ExpiryBannerBody onAnnounce={setAnnouncement} />}
    </>
  );
}
