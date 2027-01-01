"use client";

import { useId, type MouseEvent } from "react";
import { dismissInstall, promptInstall, useInstallState } from "@/lib/pwa/useInstallState";
import * as styles from "./InstallCard.css";

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])';

/** Both actions remove the card, which would drop focus to <body>: move it to the nearest visible control first. */
function focusNeighbor(card: Element): void {
  const outside = [...document.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => !card.contains(el));
  const isBefore = (el: Element) => Boolean(card.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_PRECEDING);
  // Backwards first: the control after the card in settings is a text field, which would open the phone keyboard.
  for (const el of [...outside.filter(isBefore).reverse(), ...outside.filter((el) => !isBefore(el))]) {
    el.focus({ preventScroll: true });
    if (document.activeElement === el) return;
  }
}

function leaving(action: () => void) {
  return (e: MouseEvent<HTMLButtonElement>) => {
    const card = e.currentTarget.closest("[data-testid=install-card]");
    if (card) focusNeighbor(card);
    action();
  };
}

/** The card itself; InstallCard loads it only while the flag is on. */
export function InstallCardBody({ dismissible }: { dismissible: boolean }) {
  const { canPrompt, isIos, standalone, dismissed } = useInstallState();
  const titleId = useId();

  if (standalone || (dismissible && dismissed)) return null;
  if (!canPrompt && !isIos) return null;

  return (
    <div className={styles.card} data-testid="install-card" role="group" aria-labelledby={titleId}>
      <h3 id={titleId} className={styles.title}>Install Stapler Squad</h3>
      {canPrompt ? (
        <p className={styles.text}>Add it to your home screen so it opens like an app.</p>
      ) : (
        <>
          <p className={styles.text}>iPhone and iPad send notifications only to installed apps:</p>
          <ol className={styles.steps}>
            <li>Tap the Share button in your browser.</li>
            <li>Choose &ldquo;Add to Home Screen&rdquo;.</li>
            <li>Open Stapler from the home screen, sign in, and enable notifications.</li>
          </ol>
        </>
      )}
      {(canPrompt || dismissible) && (
        <div className={styles.actions}>
          {canPrompt && (
            <button type="button" className={styles.primary} data-testid="install-app" onClick={leaving(() => void promptInstall())}>
              {/* analytics-exempt */}
              Install
            </button>
          )}
          {dismissible && (
            <button type="button" className={styles.secondary} data-testid="install-not-now" onClick={leaving(dismissInstall)}>
              {/* analytics-exempt */}
              Not now
            </button>
          )}
        </div>
      )}
    </div>
  );
}
