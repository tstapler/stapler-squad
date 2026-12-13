"use client";
// +feature: auth:more-sheet-row

import { AlertTriangle, LogOut, Lock } from "lucide-react";
import { useSignOut } from "@/components/auth/useSignOut";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import { SOON_SECONDS, chipTime, clockTime, expiryDate, hasCountdown, methodLabel } from "@/lib/auth/sessionDisplay";
import { useAuth } from "@/lib/contexts/AuthContext";
import * as styles from "./BottomNav.css";

/** The More sheet's session row and Sign out; renders nothing unless signed in with auth on. */
export function MoreSheetAuthRow({ onSignedOut }: { onSignedOut: () => void }) {
  const { authEnabled, authenticated, loadState, hasLoaded, method, expiresInSeconds } = useAuth();
  const { remainingSeconds } = useSessionClockValue();
  const { pending, signOut, errorText } = useSignOut();
  if (!authEnabled || !authenticated) return null;

  const stale = loadState === "error" && hasLoaded === true;
  const live = expiresInSeconds === undefined ? undefined : remainingSeconds;
  const counting = hasCountdown(method, live);
  const soon = counting && live <= SOON_SECONDS;
  const short = methodLabel(method).short;
  const who = short === null ? "Signed in" : `Signed in (${short})`;
  const headline = soon ? `Expires soon - ${chipTime(live)}` : counting ? `${who} - ${chipTime(live)}` : who;
  const subline = stale ? "Couldn't refresh, last known time" : counting ? `Expires ${clockTime(expiryDate(live))}` : null;

  return (
    <>
      <div
        role="group"
        aria-label="Session"
        data-testid="more-auth-row"
        className={`${styles.moreSheetAuthRow} ${soon ? styles.moreSheetAuthRowWarning : ""}`}
      >
        <span className={styles.moreSheetItemIcon} aria-hidden="true">
          {soon ? <AlertTriangle size={20} /> : <Lock size={20} />}
        </span>
        <span>
          {headline}
          {subline && <span className={styles.moreSheetAuthSub}>{subline}</span>}
        </span>
      </div>
      <button
        type="button"
        className={`${styles.moreSheetItem} ${styles.moreSheetSignOut}`}
        data-testid="more-signout"
        aria-disabled={pending}
        aria-describedby={errorText ? "more-signout-error" : undefined}
        onClick={async () => {
          if (await signOut()) onSignedOut();
        }}
      >
        {/* analytics-exempt */}
        <span className={styles.moreSheetItemIcon} aria-hidden="true"><LogOut size={20} /></span>
        <span>{pending ? "Signing out..." : "Sign out"}</span>
      </button>
      {errorText && (
        <p id="more-signout-error" role="alert" className={styles.moreSheetSignOutFailure}>
          {errorText}
        </p>
      )}
    </>
  );
}
