"use client";
// +feature: review-queue

import { useId } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { Button } from "@/components/ui/Button";
import type { DecisionPhase } from "./useDecisionRunner";
import type { WriteGate } from "./queueFeedback";
import * as styles from "./QueueDecision.css";

export interface QueueDecisionApi {
  gate: WriteGate;
  phase: DecisionPhase;
  onApprove: () => void;
  onDeny: () => void;
  onSkip: () => void;
  onRetry: () => void;
}

interface Props {
  item: Pick<ReviewItem, "sessionId" | "metadata">;
  api: QueueDecisionApi;
}

/**
 * The decision buttons shared by the ask panel (desktop) and the phone tray. Approve and Deny exist only for
 * hook-backed approvals; everything else can be skipped. All targets are 44 px or taller (Button md).
 */
export function QueueDecisionActions({ item, api }: Props) {
  const { gate, phase, onApprove, onDeny, onSkip, onRetry } = api;
  const hasApproval = !!item.metadata?.["pending_approval_id"];
  const busy = phase.phase === "pending" || phase.phase === "sent" || phase.phase === "handled";
  const writesOff = gate.blocked || busy;
  const reasonId = useId();
  // aria-disabled, not disabled: a natively disabled button leaves the tab order and hides the reason from keyboard users.
  const guarded = (fn: () => void) => () => { if (!writesOff) fn(); };
  const off = writesOff ? { "aria-disabled": true as const, "aria-describedby": reasonId } : {};
  return (
    <div className={styles.wrap}>
      <div className={styles.row} role="group" aria-label="Actions">
        {hasApproval ? (
          <>
            <Button intent="danger" size="md" {...off}
              onClick={guarded(onDeny)} data-testid={`queue-deny-${item.sessionId}`}>✗ Deny</Button>
            <Button intent="primary" size="md" {...off}
              onClick={guarded(onApprove)} data-testid={`queue-approve-${item.sessionId}`}>✓ Approve</Button>
          </>
        ) : (
          <Button intent="secondary" size="md" disabled={busy} onClick={onSkip} data-testid={`queue-skip-${item.sessionId}`}>⏭ Skip</Button>
        )}
      </div>
      <QueueDecisionNote gate={gate} phase={phase} id={reasonId} onRetry={onRetry} />
    </div>
  );
}

interface NoteProps {
  gate: QueueDecisionApi["gate"];
  phase: QueueDecisionApi["phase"];
  /** Unique per rendering: the row and the detail tray can show the same item at once. */
  id: string;
  onRetry: () => void;
  /** The note belongs to the in-row buttons, so it hides where they do (phone tray, desktop pane). */
  rowOnly?: boolean;
}

/** One status line under the decision buttons: why they are off, that a send is in flight, or the outcome. */
export function QueueDecisionNote({ gate, phase, id, onRetry, rowOnly }: NoteProps) {
  const text = phase.phase === "pending" ? "Sending…" : phase.phase === "sent" ? "Sent" : phase.phase === "failed" || phase.phase === "handled" ? phase.message : gate.reason ?? "";
  return (
    <p className={styles.note} role="status" id={id} data-decision={rowOnly ? "" : undefined} data-testid="queue-decision-note">
      {text}
      {phase.phase === "failed" && (
        <button type="button" className={styles.retry} onClick={() => { if (!gate.blocked) onRetry(); }} aria-disabled={gate.blocked || undefined}>{/* analytics-exempt */}Retry</button>
      )}
    </p>
  );
}
