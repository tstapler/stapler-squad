"use client";
// +feature: auth:passkey-proxy-login

import { useRef, useState } from "react";
import { PASSKEY_UNSUPPORTED, loginWithPasskey, passkeyCapable } from "@/lib/auth/passkey";
import { useAuth } from "@/lib/contexts/AuthContext";
import { actionButton, hintText } from "@/components/auth/authSurface.css";

const FALLBACK_NOTE = "Passkey did not work. Use the command below, then add a passkey for this address in Account.";

/** One-tap passkey sign-in. The sign-in steps stay on the page whatever happens here. */
export function PasskeySignIn() {
  const { refresh } = useAuth();
  const [working, setWorking] = useState(false);
  const [failed, setFailed] = useState(false);
  const inFlight = useRef(false);

  if (!passkeyCapable()) return <p className={hintText}>{PASSKEY_UNSUPPORTED}</p>;

  const signIn = async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setWorking(true);
    setFailed(false);
    try {
      await loginWithPasskey();
      // The login page navigates once the refreshed status says authenticated.
      if (!(await refresh({ fresh: true }))) setFailed(true);
    } catch {
      setFailed(true);
    } finally {
      inFlight.current = false;
      setWorking(false);
    }
  };

  return (
    <div>
      <button type="button" className={actionButton} aria-busy={working} aria-disabled={working} onClick={() => void signIn()}>{/* analytics-exempt */}
        {working ? "Signing in..." : "Sign in with passkey"}
      </button>
      <p className={hintText} role="status">{failed ? FALLBACK_NOTE : ""}</p>
    </div>
  );
}
