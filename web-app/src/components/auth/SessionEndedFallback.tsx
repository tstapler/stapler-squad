"use client";

import { useEffect, useRef, useState } from "react";
import { loginUrl } from "@/lib/config";
import * as styles from "./sessionBar.css";

/** Non-lazy last resort when the expiry dialog's chunk cannot load: the page stays as it is, one link leaves it. */
export function SessionEndedFallback() {
  const { pathname, search, hash } = window.location;
  const barRef = useRef<HTMLDivElement>(null);
  const linkRef = useRef<HTMLAnchorElement>(null);
  // An alert region announces content added after mount, not content present at first render.
  const [text, setText] = useState("");
  // The page is inert here, so focus would otherwise drop to body.
  useEffect(() => {
    setText("Session ended.");
    linkRef.current?.focus();
    const root = document.documentElement;
    root.style.setProperty("--expiry-banner-height", `${barRef.current?.offsetHeight ?? 0}px`);
    return () => {
      root.style.removeProperty("--expiry-banner-height");
    };
  }, []);
  return (
    <div ref={barRef} className={styles.bar} role="alert" data-testid="session-ended-fallback">
      <span>{text}</span>
      <a ref={linkRef} className={styles.barButton} href={loginUrl("expired", pathname + search + hash)}>
        {/* analytics-exempt */}
        Sign in
      </a>
    </div>
  );
}
