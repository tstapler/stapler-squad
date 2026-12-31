"use client";
// +feature: auth:owner-sign-in-prompt

import { useCallback, useEffect, useRef, useState } from "react";
import { ModalBlurb, ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { getAuthStatus } from "@/lib/auth/passkey";
import { isLoopbackOrigin, localSignInCommand, parseSignInLink } from "@/lib/auth/signInCommand";
import { useAuth } from "@/lib/contexts/AuthContext";
import { actionButton, commandBlock, hintText, nameInput, nameRow, quietButton, statusText } from "./authSurface.css";
import { SignInCommand } from "./SignInCommand";
import * as styles from "./SessionExpiredOverlay.css";

export const OWNER_SIGN_IN_POLL_MS = 2000;

const NOT_YET = "Not signed in yet.";
const BAD_LINK = "That doesn't look like a sign-in link from this page.";

/** Asks for a sign-in session, and reports done as soon as the server sees one. */
export default function OwnerSignInDialog({ onDone }: { onDone: (signedIn: boolean) => void }) {
  const { localTokenHeaderHint, refresh } = useAuth();
  const [message, setMessage] = useState("");
  const [pasted, setPasted] = useState("");
  const headingRef = useRef<HTMLHeadingElement>(null);
  const finished = useRef(false);
  const origin = window.location.origin;
  const localCommand = isLoopbackOrigin(origin) ? localSignInCommand(origin, localTokenHeaderHint) : null;

  // The status hint is where the command reads the token from.
  useEffect(() => void refresh({ fresh: true }), [refresh]);

  const check = useCallback(
    async (manual: boolean) => {
      const status = await getAuthStatus().catch(() => null);
      if (finished.current) return;
      if (status?.owner_signed_in || (status?.auth_enabled && status.authenticated)) {
        finished.current = true;
        onDone(true);
      } else if (manual) {
        setMessage(status ? NOT_YET : "Can't reach the server");
      }
    },
    [onDone],
  );

  useEffect(() => {
    const timer = setInterval(() => void check(false), OWNER_SIGN_IN_POLL_MS);
    return () => clearInterval(timer);
  }, [check]);

  const openLink = () => {
    const target = parseSignInLink(pasted, origin);
    setMessage(target === null ? BAD_LINK : "");
    // A new tab, so the pending action on this page survives.
    if (target !== null) window.open(target, "_blank", "noopener");
  };

  return (
    <ModalFrame
      onClose={() => onDone(false)}
      described
      size="md"
      focus={{ initial: headingRef }}
      testIds={{ panel: "owner-sign-in-dialog" }}
    >
      <div className={styles.dialog}>
        <ModalHeading ref={headingRef} tabIndex={-1} className={styles.heading}>
          Sign in to continue
        </ModalHeading>
        <ModalBlurb className={styles.body}>
          Only the owner can do this, so this browser has to be signed in. Your action runs as soon as you are.
        </ModalBlurb>
        <ol className={styles.steps}>
          <li>
            Run this in a terminal on your computer
            <div className={styles.stepBody}>
              {localCommand ? (
                <>
                  <pre className={commandBlock} tabIndex={0} data-testid="owner-command">{localCommand}</pre>
                  {/* Without clipboard access the block above is still selectable. */}
                  <button type="button" className={quietButton} onClick={() => void navigator.clipboard?.writeText(localCommand)}>{/* analytics-exempt */}
                    Copy command
                  </button>
                </>
              ) : (
                <SignInCommand testId="owner-command" nameInput="when-unset" />
              )}
            </div>
          </li>
          <li>
            Open the link it prints in this browser, or paste it here
            <div className={nameRow}>
              <input className={nameInput} aria-label="Paste the sign-in link" value={pasted} autoComplete="off" spellCheck={false}
                onChange={(e) => setPasted(e.target.value)} />
              <button type="button" className={quietButton} onClick={openLink}>{/* analytics-exempt */}
                Open link
              </button>
            </div>
          </li>
        </ol>
        <p className={hintText}>The link works once and lasts 60 seconds.</p>
        <p className={statusText} role="status">{message}</p>
        <div className={styles.buttonRow}>
          <button type="button" className={actionButton} onClick={() => void check(true)}>{/* analytics-exempt */}
            I&apos;ve signed in
          </button>
          <button type="button" className={quietButton} onClick={() => onDone(false)}>{/* analytics-exempt */}
            Cancel
          </button>
        </div>
      </div>
    </ModalFrame>
  );
}
