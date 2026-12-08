"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { AlertCircle, Info } from "lucide-react";
import { useAuth } from "@/lib/contexts/AuthContext";
import * as styles from "./login.css";
import { PasskeySignIn } from "./PasskeySignIn";
import { PhoneHint, SignInSteps } from "./SignInSteps";

const NOT_YET = "Not signed in yet. Run the command, then open the link.";
const INVALID_CODE =
  "That link expired or was already used. Links last 60 seconds and work once. Run the command again to get a new one.";
const SIGNED_OUT = "You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged.";
const EXPIRED = "Stapler Squad sessions last 12 hours.";
const INVALID_CODE_PARAMS = new Set(["invalid_code", "expired_code", "rate_limited"]);

interface TokenModeLoginProps {
  reason: string | null;
  error: string | null;
}

/**
 * Sign-in for a server with `local_code` login: notices for the `reason`/`error` query values, the
 * three steps, and a status re-check on tab focus. The parent navigates once status says authenticated.
 */
export function TokenModeLogin({ reason, error }: TokenModeLoginProps) {
  const { authenticated, refresh, loginMethods, hasCredentials } = useAuth();
  const headingRef = useRef<HTMLHeadingElement>(null);
  const [checking, setChecking] = useState(false);
  const [checkedManually, setCheckedManually] = useState(false);
  const inFlight = useRef(false);

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  const check = useCallback(
    async (manual: boolean) => {
      if (inFlight.current) return;
      inFlight.current = true;
      if (manual) setChecking(true);
      try {
        await refresh({ fresh: true });
        if (manual) setCheckedManually(true);
      } finally {
        inFlight.current = false;
        setChecking(false);
      }
    },
    [refresh],
  );
  const checkRef = useRef(check);
  checkRef.current = check;

  useEffect(() => {
    const onReturn = () => void checkRef.current(false);
    const onVisible = () => {
      if (document.visibilityState === "visible") onReturn();
    };
    window.addEventListener("focus", onReturn);
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.removeEventListener("focus", onReturn);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, []);

  const expired = reason === "expired";
  return (
    <>
      <div className={styles.logo} aria-hidden="true">⚔️</div>
      <h1 ref={headingRef} tabIndex={-1} className={styles.heading}>
        {expired ? "Your session ended. Sign in again." : "Sign in to Stapler Squad"}
      </h1>
      <p className={styles.subtitle}>This workspace requires a one-time sign-in link.</p>
      {reason === "signed_out" && (
        <p className={styles.noticeInfo} role="status"><Info size={16} aria-hidden="true" /><span>{SIGNED_OUT}</span></p>
      )}
      {expired && <p className={styles.noticeInfo} role="status"><Info size={16} aria-hidden="true" /><span>{EXPIRED}</span></p>}
      {error !== null && INVALID_CODE_PARAMS.has(error) && (
        <p className={styles.noticeFailure} role="alert"><AlertCircle size={16} aria-hidden="true" /><span>{INVALID_CODE}</span></p>
      )}
      {/* No stored passkey: login/begin would answer 412, so offer only the command. */}
      {loginMethods?.includes("passkey") && hasCredentials && <PasskeySignIn />}
      <SignInSteps
        onCheck={() => void check(true)}
        checking={checking}
        checkMessage={checkedManually && !authenticated ? NOT_YET : ""}
      />
      <PhoneHint />
    </>
  );
}
