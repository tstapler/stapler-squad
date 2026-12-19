"use client";

import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./VaguenessPromptModal.css";

interface VaguenessPromptModalProps {
  itemTitle: string;
  /** Dismiss modal and re-open form focused on description */
  onRefine: () => void;
  /** Dismiss modal, trigger triage explicitly */
  onProceed: () => void;
}

/**
 * VaguenessPromptModal — shown after creating an item with a short description
 * and no acceptance criteria. Forces user to choose between refining the item
 * or proceeding with triage on the thin description.
 *
 * No escape-key dismissal: the user must choose one of the two explicit options.
 */
export function VaguenessPromptModal({ itemTitle, onRefine, onProceed }: VaguenessPromptModalProps) {
  return (
    <ModalFrame onClose={onRefine} dismissible={false} size="sm" testIds={{ panel: "vagueness-prompt-modal" }}>
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>Item created.</ModalHeading>
        <p className={styles.itemTitle}>&ldquo;{itemTitle}&rdquo;</p>
        <p className={styles.body}>
          The description is brief and has no acceptance criteria. Triage works
          best with more context.
        </p>
        <p className={styles.prompt}>What would you like to do?</p>
        <div className={styles.actions}>
          <button
            type="button"
            className={styles.primaryButton}
            onClick={onRefine}
            data-testid="vagueness-refine-button"
          >{/* analytics-exempt */}
            Add more detail
          </button>
          <button
            type="button"
            className={styles.secondaryButton}
            onClick={onProceed}
            data-testid="vagueness-proceed-button"
          >{/* analytics-exempt */}
            Run triage anyway
          </button>
        </div>
      </div>
    </ModalFrame>
  );
}
