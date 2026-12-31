"use client";

// +feature: ui:install-card

import { PWA_INSTALL_PROMPT_FLAG } from "@/lib/features/flagStore";
import { useFeatureFlags } from "@/lib/contexts/FeatureFlagsContext";
import { dismissInstall, promptInstall, useInstallState } from "@/lib/pwa/useInstallState";
import * as styles from "./InstallCard.css";

/**
 * Offers to install the app: a button where the browser gives a prompt, written steps on iOS.
 * `dismissible={false}` is for push settings, where iOS cannot get notifications without installing.
 */
export function InstallCard({ dismissible = true }: { dismissible?: boolean }) {
  const { flags } = useFeatureFlags();
  const { canPrompt, isIos, standalone, dismissed } = useInstallState();

  if (!flags[PWA_INSTALL_PROMPT_FLAG] || standalone || (dismissible && dismissed)) return null;
  if (!canPrompt && !isIos) return null;

  return (
    <section className={styles.card} data-testid="install-card" aria-label="Install Stapler Squad">
      <h3 className={styles.title}>Install Stapler Squad</h3>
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
            <button type="button" className={styles.primary} data-testid="install-app" onClick={() => void promptInstall()}>
              {/* analytics-exempt */}
              Install
            </button>
          )}
          {dismissible && (
            <button type="button" className={styles.secondary} data-testid="install-not-now" onClick={dismissInstall}>
              {/* analytics-exempt */}
              Not now
            </button>
          )}
        </div>
      )}
    </section>
  );
}
