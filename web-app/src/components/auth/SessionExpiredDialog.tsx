"use client";
// +feature: auth:session-expired-overlay

import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ModalBlurb, ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { onSessionExpired, reloadAfterReauth } from "@/lib/auth/authEvents";
import type { AuthMethod } from "@/lib/auth/passkey";
import { clockTime } from "@/lib/auth/sessionDisplay";
import { navigateToLogin } from "@/lib/config";
import { useAuth } from "@/lib/contexts/AuthContext";
import { actionButton, quietButton } from "./authSurface.css";
import { lockPage, unlockPage } from "./pageInert";
import { SessionExpiredBar } from "./SessionExpiredBar";
import { SignInCommand } from "./SignInCommandLazy";
import * as styles from "./SessionExpiredOverlay.css";

type Phase = "closed" | "open" | "collapsed";

const NOT_YET = "Not signed in yet.";
const UNREACHABLE = "Can't reach the server";
const METHOD_PHRASE: Partial<Record<AuthMethod, string>> = { local_code: "a sign-in link", passkey: "a passkey", token: "an API token" };

/**
 * Modal alertdialog shown in place when the session ends (a 401 or a confirmed expiry). It never
 * unmounts the page (it only makes it inert while open), so drafts survive; "Keep looking" collapses it to a bar.
 * Mounted by `SessionExpiredOverlay` on the first expiry, already open.
 */
export function SessionExpiredDialog({ openedFrom }: { openedFrom: HTMLElement | null }) {
  const { authenticated, method, loadState, errorKind, refresh } = useAuth();
  const [phase, setPhase] = useState<Phase>("open");
  const [endedAt, setEndedAt] = useState<Date>(() => new Date());
  const [message, setMessage] = useState("");
  const [checking, setChecking] = useState(false);
  const phaseRef = useRef<Phase>("open");
  phaseRef.current = phase;
  const lastMethod = useRef(method);
  if (authenticated && method) lastMethod.current = method;
  const previousFocus = useRef<HTMLElement | null>(openedFrom);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const inFlight = useRef(false);
  const reloaded = useRef(false);

  useEffect(
    () =>
      onSessionExpired(() => {
        if (phaseRef.current !== "closed") return;
        previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        setEndedAt(new Date());
        setMessage("");
        setPhase("open");
      }),
    [],
  );

  useEffect(() => {
    if (phase !== "open") return undefined;
    lockPage();
    headingRef.current?.focus();
    return unlockPage;
  }, [phase]);

  const check = useCallback(
    async (manual: boolean) => {
      if (inFlight.current) return;
      inFlight.current = true;
      if (manual) setChecking(true);
      const result = await refresh({ fresh: true });
      inFlight.current = false;
      setChecking(false);
      if (result === true) {
        if (!reloaded.current) {
          reloaded.current = true;
          reloadAfterReauth();
        }
      } else if (manual) {
        setMessage(result === false ? NOT_YET : UNREACHABLE);
      }
    },
    [refresh],
  );
  const checkRef = useRef(check);
  checkRef.current = check;

  useEffect(() => {
    if (phase === "closed") return undefined;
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
  }, [phase]);

  const collapse = () => {
    // Un-inert first: the frame returns focus to previousFocus on unmount, and an inert element cannot take focus.
    unlockPage();
    setPhase("collapsed");
  };

  if (phase === "closed") return null;
  if (phase === "collapsed") {
    const reopen = () => {
      // Escape restores the element focused before this reopen; the bar button is about to unmount, so it never counts.
      const active = document.activeElement;
      if (active instanceof HTMLElement && !active.closest('[data-testid="session-expired-bar"]')) previousFocus.current = active;
      setPhase("open");
    };
    return createPortal(<SessionExpiredBar onReopen={reopen} />, document.body);
  }

  const proxy = loadState === "error" && errorKind === "html";
  const phrase = lastMethod.current ? METHOD_PHRASE[lastMethod.current] : undefined;

  return (
    <ModalFrame
      onClose={collapse}
      role="alertdialog"
      described
      size="md"
      focus={{ initial: headingRef, restore: previousFocus }}
      testIds={{ panel: "session-expired-dialog", overlay: "session-expired-overlay" }}
    >
      <div className={styles.dialog}>
        <ModalHeading ref={headingRef} tabIndex={-1} className={styles.heading}>
          {proxy ? "Your workspace sign-in expired" : `Your session ended at ${clockTime(endedAt)}`}
        </ModalHeading>
        <ModalBlurb className={styles.body}>
          {proxy
            ? "The proxy in front of Stapler Squad needs you to sign in again. Reloading discards anything you have not sent. Copy it first, then reload."
            : `Your work on this page is still here. Sign in again and the page will reload.${phrase ? ` You were signed in with ${phrase}.` : ""}`}
        </ModalBlurb>
        {proxy ? (
          <div className={styles.buttonRow}>
            <button type="button" className={actionButton} onClick={reloadAfterReauth}>{/* analytics-exempt */}
              Reload page
            </button>
            <button type="button" className={quietButton} onClick={collapse}>{/* analytics-exempt */}
              Keep looking at the page
            </button>
          </div>
        ) : (
          <>
            <ol className={styles.steps}>
              <li>
                Run this in a terminal on your computer
                <div className={styles.stepBody}>
                  <SignInCommand testId="overlay-command" nameInput="when-unset" />
                </div>
              </li>
              <li>Open the link it prints in this browser</li>
              <li>
                <button
                  type="button"
                  className={quietButton}
                  aria-busy={checking}
                  aria-disabled={checking}
                  onClick={() => void check(true)}
                >
                  {/* analytics-exempt */}
                  {checking ? "Checking..." : "Check again"}
                </button>
              </li>
            </ol>
            <p className={styles.status} role="status" data-testid="overlay-check-status">{message}</p>
            <div className={styles.buttonRow}>
              <button type="button" className={quietButton} onClick={() => navigateToLogin("expired")}>{/* analytics-exempt */}
                Go to sign-in page
              </button>
              <button type="button" className={quietButton} onClick={collapse}>{/* analytics-exempt */}
                Keep looking at the page
              </button>
            </div>
            <p className={styles.hint}>Go to sign-in page leaves this page, so anything you have not sent is lost.</p>
          </>
        )}
      </div>
    </ModalFrame>
  );
}
