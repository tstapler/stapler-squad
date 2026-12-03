"use client";
// +feature: auth:header-indicator

import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import { AlertTriangle, Clock, Lock } from "lucide-react";
import { AppLink } from "@/components/ui/AppLink";
import { Tooltip } from "@/components/ui/Tooltip";
import { SignInCommand } from "@/components/auth/SignInCommandLazy";
import { useSignOut } from "@/components/auth/useSignOut";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import {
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

const FOCUSABLE = "a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), [tabindex]:not([tabindex='-1'])";
const STALE_NAME = "connection check failed, showing last known time";

/** Header chip showing how you are signed in and for how long, with a disclosure menu (Account, Sign out). */
export function AuthIndicator({ variant = "header", compact = false }: { variant?: "header" | "drawer"; compact?: boolean } = {}) {
  const { authEnabled, authenticated, loadState, hasLoaded, method, expiresInSeconds } = useAuth();
  const { remainingSeconds } = useSessionClockValue();
  const { pending, signOut, errorText } = useSignOut();
  const [open, setOpen] = useState(false);
  const [showCommand, setShowCommand] = useState(false);
  const menuId = useId();
  const wrapperRef = useRef<HTMLDivElement>(null);
  const chipRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState<{ top: number; left: number } | undefined>();
  const inDrawer = variant === "drawer";
  const VIEWPORT_MARGIN = 8;

  const inside = useCallback((n: EventTarget | null) => n instanceof Node && (!!wrapperRef.current?.contains(n) || !!panelRef.current?.contains(n)), []);

  // Drawer panel is portaled to body (escapes the drawer's overflow clipping and z-index cap) and clamped to the viewport.
  const reposition = useCallback(() => {
    const chipEl = chipRef.current;
    const panelEl = panelRef.current;
    if (!inDrawer || !chipEl || !panelEl) return;
    const r = chipEl.getBoundingClientRect();
    const vw = window.visualViewport?.width ?? window.innerWidth;
    const vh = window.visualViewport?.height ?? window.innerHeight;
    const w = panelEl.offsetWidth;
    const h = panelEl.offsetHeight;
    const top = Math.max(VIEWPORT_MARGIN, Math.min(r.bottom - h, vh - VIEWPORT_MARGIN - h));
    const left = Math.max(VIEWPORT_MARGIN, Math.min(r.right + VIEWPORT_MARGIN, vw - VIEWPORT_MARGIN - w));
    setPosition((p) => (p && p.top === top && p.left === left ? p : { top, left }));
  }, [inDrawer]);

  useLayoutEffect(() => {
    if (open) reposition();
  }, [open, reposition, showCommand, compact]);

  useEffect(() => {
    if (!open || !inDrawer) return undefined;
    const vv = window.visualViewport;
    window.addEventListener("resize", reposition);
    window.addEventListener("scroll", reposition, true);
    document.addEventListener("transitionend", reposition, true);
    vv?.addEventListener("resize", reposition);
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(reposition);
      if (chipRef.current) observer.observe(chipRef.current);
      const drawer = chipRef.current?.closest("nav");
      if (drawer) observer.observe(drawer);
      if (panelRef.current) observer.observe(panelRef.current);
    }
    return () => {
      window.removeEventListener("resize", reposition);
      window.removeEventListener("scroll", reposition, true);
      document.removeEventListener("transitionend", reposition, true);
      vv?.removeEventListener("resize", reposition);
      observer?.disconnect();
    };
  }, [open, inDrawer, reposition]);

  useEffect(() => {
    if (!open) return undefined;
    const onOutside = (e: MouseEvent) => {
      if (!inside(e.target)) setOpen(false);
    };
    // Escape closes even when focus is on body (Safari does not focus buttons on click).
    const onEscape = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      chipRef.current?.focus();
    };
    document.addEventListener("mousedown", onOutside);
    document.addEventListener("keydown", onEscape);
    return () => {
      document.removeEventListener("mousedown", onOutside);
      document.removeEventListener("keydown", onEscape);
    };
  }, [open, inside]);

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
  // The portaled panel is last in the DOM, so Tab hops between chip, panel and the next stop by hand.
  const onKeyDown = (e: ReactKeyboardEvent) => {
    if (e.key === "Escape" && open) {
      e.stopPropagation();
      close(true);
      return;
    }
    if (e.key !== "Tab" || !open || !inDrawer || !panelRef.current) return;
    const panelEl = panelRef.current;
    const stops = Array.from(panelEl.querySelectorAll<HTMLElement>(FOCUSABLE));
    const active = document.activeElement;
    if (active === chipRef.current && !e.shiftKey && stops.length > 0) {
      e.preventDefault();
      stops[0].focus();
    } else if (e.shiftKey && active === stops[0]) {
      e.preventDefault();
      chipRef.current?.focus();
    } else if (!e.shiftKey && active === stops[stops.length - 1]) {
      e.preventDefault();
      setOpen(false);
      const chipEl = chipRef.current;
      const outside = Array.from(document.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
        (n) => !panelEl.contains(n) && !n.closest("[hidden], [inert]") && getComputedStyle(n).visibility !== "hidden",
      );
      const at = chipEl ? outside.indexOf(chipEl) : -1;
      // First later stop that accepts focus; none (or the chip not found) leaves focus on the chip.
      let landed = false;
      for (const n of at >= 0 ? outside.slice(at + 1) : []) {
        n.focus();
        if (document.activeElement === n) {
          landed = true;
          break;
        }
      }
      if (!landed) chipEl?.focus();
    }
  };

  const chipButton = (
    <button
      ref={chipRef}
      type="button"
      className={`${styles.chip} ${soon ? styles.chipWarning : ""}`}
      aria-label={name}
      aria-expanded={open}
      aria-controls={menuId}
      data-auth-chip=""
      onClick={() => setOpen((o) => !o)}
    >
      {/* analytics-exempt */}
      {soon ? <AlertTriangle size={14} aria-hidden="true" /> : counting ? <Clock size={14} aria-hidden="true" /> : <Lock size={14} aria-hidden="true" />}
      <span className={compact ? styles.compactText : undefined}>{text}</span>
      {soon && !ended && <span className={compact ? styles.compactText : undefined}>Expires soon</span>}
      {stale && <span className={styles.staleDot} aria-hidden="true" />}
    </button>
  );

  const panel = (
    <div
      ref={panelRef}
      id={menuId}
      role="group"
      aria-label="Session"
      className={`${styles.panel} ${inDrawer ? `${styles.panelFixed} ${styles.drawerVars}` : ""}`}
      style={inDrawer && position ? position : undefined}
      hidden={!open}
    >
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
  );

  return (
    <div
      ref={wrapperRef}
      className={styles.wrapper}
      onKeyDown={onKeyDown}
      onBlur={(e) => {
        const next = e.relatedTarget;
        if (open && next instanceof Node && !inside(next)) setOpen(false);
      }}
    >
      {compact ? (
        <Tooltip label={`${text}${soon && !ended ? ", Expires soon" : ""}. Open account menu`} side="right">
          {chipButton}
        </Tooltip>
      ) : (
        chipButton
      )}
      {inDrawer ? createPortal(panel, document.body) : panel}
    </div>
  );
}
