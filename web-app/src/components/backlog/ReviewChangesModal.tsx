"use client";
// +feature: backlog:review-changes-modal

import type { RefObject } from "react";
import { useCallback, useEffect, useState } from "react";
import { createClient } from "@connectrpc/connect";
import { getConnectTransport } from "@/lib/api/transport";
import { BacklogService } from "@/gen/session/v1/backlog_pb";
import { DiffRenderer } from "@/components/shared/DiffRenderer";
import { getErrorMessage } from "@/lib/utils/connectError";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import {
  shell,
  modalHeader,
  modalTitle,
  modalLabel,
  closeButton,
  modalBody,
  openTerminalLink,
} from "./ReviewChangesModal.css";

interface ReviewChangesModalProps {
  itemId: string;
  sessionId?: string;
  sessionTitle?: string;
  onClose: () => void;
  triggerRef?: RefObject<HTMLElement | null>;
}

export function ReviewChangesModal({ itemId, sessionId, sessionTitle, onClose, triggerRef }: ReviewChangesModalProps) {
  const [diff, setDiff] = useState<{ content: string; added: number; removed: number } | null>(null);
  const [loading, setLoading] = useState(true);
  // Distinct from a genuinely empty diff — a fetch failure must not render as
  // "No changes to display", which looks identical to real emptiness and hides
  // exactly the case a reviewer most needs to notice (see
  // docs/tasks/backlog-feature-improvement.md, Manual Gates section).
  const [fetchError, setFetchError] = useState<string | null>(null);

  const fetchDiff = useCallback(() => {
    setLoading(true);
    setFetchError(null);
    const transport = getConnectTransport();
    const client = createClient(BacklogService, transport);

    client.getBacklogItemDiff({ itemId }).then((resp) => {
      setDiff({ content: resp.diff, added: resp.added, removed: resp.removed });
    }).catch((err: unknown) => {
      setFetchError(getErrorMessage(err, "Could not reach the server."));
    }).finally(() => setLoading(false));
  }, [itemId]);

  useEffect(() => {
    fetchDiff();
  }, [fetchDiff]);

  return (
    <ModalFrame onClose={onClose} size="xl" focus={{ restore: triggerRef }} testIds={{ panel: "review-changes-modal" }}>
      <div className={shell}>
        <div className={modalHeader}>
          <ModalHeading className={modalTitle}>{sessionTitle ?? itemId}</ModalHeading>
          <span className={modalLabel}>Changes</span>
          {sessionId && (
            <a
              className={openTerminalLink}
              href={`/?session=${sessionId}`}
              title="Open session in terminal"
            >
              Open in Terminal ↗
            </a>
          )}
          <button className={closeButton} onClick={onClose} aria-label="Close changes viewer">{/* analytics-exempt */}
            ✕
          </button>
        </div>
        <div className={modalBody}>
          <DiffRenderer
            content={diff?.content ?? ""}
            added={diff?.added ?? 0}
            removed={diff?.removed ?? 0}
            loading={loading}
            error={fetchError}
            onRefresh={fetchDiff}
          />
        </div>
      </div>
    </ModalFrame>
  );
}
