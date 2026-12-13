"use client";

import { useCallback, useRef, useState } from "react";
import { useAuth } from "@/lib/contexts/AuthContext";

export const SIGN_OUT_FAILED = "Couldn't sign out. Check your connection and try again.";
const SIGN_OUT_FALLBACK = "Closing this tab and clearing site data also removes the cookie.";

/**
 * Sign-out for the chip menu and the More sheet. A second activation while one is running is
 * ignored; on success the page is already navigating, so `pending` stays true.
 */
export function useSignOut() {
  const { logout } = useAuth();
  const [pending, setPending] = useState(false);
  const [failures, setFailures] = useState(0);
  const inFlight = useRef(false);

  const signOut = useCallback(async (): Promise<boolean> => {
    if (inFlight.current) return false;
    inFlight.current = true;
    setPending(true);
    const result = await logout();
    inFlight.current = false;
    if (!result.ok) {
      setPending(false);
      setFailures((n) => n + 1);
    }
    return result.ok;
  }, [logout]);

  const errorText = failures === 0 ? null : failures === 1 ? SIGN_OUT_FAILED : `${SIGN_OUT_FAILED} ${SIGN_OUT_FALLBACK}`;
  return { pending, signOut, errorText };
}
