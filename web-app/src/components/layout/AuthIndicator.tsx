"use client";
// +feature: auth:header-indicator

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import { AlertTriangle, Clock, Lock } from "lucide-react";
import { AppLink } from "@/components/ui/AppLink";
import { SignInCommand } from "@/components/auth/SignInCommand";
import { useSignOut } from "@/components/auth/useSignOut";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import {
  AUTH_MENU_ID,
  SOON_SECONDS,
  chipTime,
  clockTime,
  expiryDate,
  hasCountdown,
  methodLabel,
  shortTime,
  spokenTime,
} from "@/lib/auth/sessionDisplay";
import { useAuth } from "@/lib/contexts/AuthContext";
import { routes } from "@/lib/routes";
import * as styles from "./AuthIndicator.css";

const STALE_NAME = "connection check failed, showing last known time";

/** Header chip showing how you are signed in and for how long, with a disclosure menu (Account, Sign out). */
export function AuthIndicator({ variant = "header", compact = false }: { variant?: "header" | "drawer"; compact?: boolean } = {}) {
  const { authEnabled, authenticated, loadState, hasLoaded, method, expiresInSeconds } = useAuth();
  const { remainingSeconds } = useSessionClockValue();
  const { pending, signOut, errorText } = useSignOut();
  const [open, setOpen] = useState(false);
  const [showCommand, setShowCommand] = useState(false);
  const wrapperRef = useRef<HTMLDivElement>(null);
  const chipRef = useRef<HTMLButtonElement>(null);
  const [anchor, setAnchor] = useState<{ left: number; bottom: number } | undefined>();
  const inDrawer = variant === "drawer";

  // The drawer clips overflow, so its panel is fixed and anchored beside the chip.
  useLayoutEffect(() => {
    if (!open || !inDrawer || !chipRef.current) return;
    const r = chipRef.current.getBoundingClientRect();
    setAnchor({ left: r.right + 8, bottom: window.innerHeight - r.bottom });
  }, [open, inDrawer]);

  useEffect(() => {
    if (!open) return undefined;
    const onOutside = (e: MouseEvent) => {
      if (e.target instanceof Node && !wrapperRef.current?.contains(e.target)) setOpen(false);
    };
    document.addEventListener("mousedown", onOutside);
    return () => document.removeEventListener("mousedown", onOutside);
  }, [open]);

  const settled = hasLoaded === true || loadState === "ready";
  // Header: reserve the slot while status loads so it does not shift. Drawer: render nothing, so no blank pill shows when auth is off.
  if (!settled) return inDrawer ? null : <span className={styles.placeholder} aria-hidden="true" data-testid="auth-chip-placeholder" />;
  if (!authEnabled || !authenticated) return null;

  const stale = loadState === "error" && hasLoaded === true;
  const label = methodLabel(method);
  const live = expiresInSeconds === undefined ? undefined : remainingSeconds;
  const counting = hasCountdown(method, live);
  const ended = counting && live === 0;
  const soon = counting && live <= SOON_SECONDS;

  const withMethod = method === "unknown" || method === undefined ? "Signed in" : `Signed in with ${label.long === "Sign-in link" ? "sign-in link" : label.long}`;
  const name = ended
    ? `Signed out. Open account menu${stale ? `, ${STALE_NAME}` : ""}`
    : `${withMethod}${counting ? `, expires in ${spokenTime(live)}` : ""}. Open account menu${stale ? `, ${STALE_NAME}` : ""}`;
  const text = ended ? "Signed out" : counting ? chipTime(live) : "Signed in";

  const close = (returnFocus: boolean) => {
    setOpen(false);
    if (returnFocus) chipRef.current?.focus();
  };
  const onKeyDown = (e: ReactKeyboardEvent) => {
    if (e.key === "Escape" && open) {
      e.stopPropagation();
      close(true);
    }
  };

  return (
    <div
      ref={wrapperRef}
      className={styles.wrapper}
      onKeyDown={onKeyDown}
      onBlur={(e) => {
        const next = e.relatedTarget;
        if (open && next instanceof Node && !wrapperRef.current?.contains(next)) setOpen(false);
      }}
    >
      <button
        ref={chipRef}
        type="button"
        className={`${styles.chip} ${soon ? styles.chipWarning : ""}`}
        aria-label={name}
        aria-expanded={open}
        aria-controls={AUTH_MENU_ID}
        onClick={() => setOpen((o) => !o)}
      >
        {/* analytics-exempt */}
        {soon ? <AlertTriangle size={14} aria-hidden="true" /> : counting ? <Clock size={14} aria-hidden="true" /> : <Lock size={14} aria-hidden="true" />}
        <span className={compact ? styles.compactText : undefined}>{text}</span>
        {soon && !ended && <span className={compact ? styles.compactText : undefined}>Expires soon</span>}
        {stale && <span className={styles.staleDot} aria-hidden="true" />}
      </button>
      <div id={AUTH_MENU_ID} role="group" aria-label="Session" className={`${styles.panel} ${inDrawer ? styles.panelFixed : ""}`}
        style={inDrawer && anchor ? { left: anchor.left, bottom: anchor.bottom } : undefined}
        hidden={!open}>
        <p className={styles.panelTitle}>Signed in</p>
        <p className={styles.panelLine}>Method: {label.long}</p>
        {counting && <p className={styles.panelLine}>{`Expires ${clockTime(expiryDate(live))} (in ${shortTime(live)})`}</p>}
        {method === "token" && <p className={styles.panelLine}>No expiry</p>}
        {stale && <p className={styles.panelLine}>Couldn&apos;t refresh. Showing the last known time.</p>}
        {soon && (
          <>
            <button type="button" className={styles.menuItem} aria-expanded={showCommand} onClick={() => setShowCommand((s) => !s)}>
              {/* analytics-exempt */}
              Session ends soon. Show sign-in command
            </button>
            {showCommand && <SignInCommand testId="chip-command" nameInput="when-unset" />}
          </>
        )}
        <ul className={styles.menuList}>
          <li>
            <AppLink href={routes.account} className={styles.menuItem} onClick={() => close(false)}>
              Account
            </AppLink>
          </li>
          <li>
            <button
              type="button"
              className={styles.menuItem}
              aria-disabled={pending}
              aria-describedby={errorText ? "auth-signout-error" : undefined}
              onClick={() => void signOut()}
            >
              {/* analytics-exempt */}
              {pending ? "Signing out..." : "Sign out"}
            </button>
          </li>
        </ul>
        {errorText && (
          <p id="auth-signout-error" role="alert" className={styles.failureText}>
            {errorText}
          </p>
        )}
      </div>
    </div>
  );
}
