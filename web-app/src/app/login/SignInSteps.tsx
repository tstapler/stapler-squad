"use client";
// +feature: auth:sign-in-steps

import { useState } from "react";
import { parseSignInLink } from "@/lib/auth/signInCommand";
import { assignLocation } from "@/lib/nav";
import { SignInCommand } from "@/components/auth/SignInCommand";
import { actionButton, hintText, nameInput, nameLabel, nameRow, quietButton, statusText } from "@/components/auth/authSurface.css";
import * as styles from "./login.css";

const BAD_LINK_HINT = "That doesn't look like a sign-in link from this page. Copy the whole link the command printed.";

interface SignInStepsProps {
  onCheck: () => void;
  checking: boolean;
  /** Result of the last manual check; empty until there is one. */
  checkMessage: string;
}

/** The three-step sign-in flow: run the command, open the link (or paste it), come back. */
export function SignInSteps({ onCheck, checking, checkMessage }: SignInStepsProps) {
  const [pasted, setPasted] = useState("");
  const [linkHint, setLinkHint] = useState(false);

  // The pasted text is only parsed: it is never stored, logged or navigated to, only the rebuilt path is.
  const openLink = () => {
    const target = parseSignInLink(pasted, window.location.origin);
    if (target === null) {
      setLinkHint(true);
      return;
    }
    setLinkHint(false);
    assignLocation(target);
  };

  return (
    <ol className={styles.steps}>
      <li className={styles.step}>
        Run this in a terminal on the workspace
        <div className={styles.stepBody}>
          <SignInCommand testId="signin-command" />
        </div>
      </li>
      <li className={styles.step}>
        Open the link it prints in this browser, or paste it into the field &quot;Paste the sign-in link&quot;
        <div className={styles.stepBody}>
          <p className={hintText}>The link works once and lasts 60 seconds. Don&apos;t share it. Link on another device? Paste it here.</p>
          <div className={nameRow}>
            <label className={nameLabel} htmlFor="paste-sign-in-link">Paste the sign-in link</label>
            <div className={styles.pasteRow}>
              <input
                id="paste-sign-in-link"
                className={nameInput}
                style={{ flex: "1 1 12rem", width: "auto" }}
                value={pasted}
                autoComplete="off"
                spellCheck={false}
                aria-describedby={linkHint ? "paste-link-hint" : undefined}
                onChange={(e) => {
                  setPasted(e.target.value);
                  setLinkHint(false);
                }}
              />
              <button type="button" className={quietButton} onClick={openLink}>{/* analytics-exempt */}
                Open link
              </button>
            </div>
            {linkHint && (
              <p id="paste-link-hint" className={hintText} data-testid="paste-link-hint">{BAD_LINK_HINT}</p>
            )}
          </div>
        </div>
      </li>
      <li className={styles.step}>
        Come back here
        <div className={styles.stepBody}>
          <button
            type="button"
            className={actionButton}
            aria-busy={checking}
            aria-disabled={checking}
            onClick={onCheck}
          >
            {/* analytics-exempt */}
            {checking ? "Checking..." : "Check again"}
          </button>
          <p className={hintText}>Checks automatically when you return to this tab.</p>
          <p className={statusText} role="status" data-testid="check-status">{checkMessage}</p>
        </div>
      </li>
    </ol>
  );
}

export function PhoneHint() {
  return (
    <p className={hintText} data-testid="phone-hint">
      On a phone? You can&apos;t run step 1 here. Run step 1 on a computer, then paste the link here.
    </p>
  );
}
