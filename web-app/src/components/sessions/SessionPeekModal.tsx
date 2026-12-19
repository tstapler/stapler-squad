"use client";

import { useContext, useEffect, useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import type { Session } from "@/gen/session/v1/types_pb";
import { SessionDetail } from "./SessionDetail";
import { BacklogOriginBadge } from "@/components/shared/BacklogOriginBadge";
import { PaneContext } from "@/components/pane/PaneContext";
import { modalHeader, modalTitle, peekBadge, closeButton, modalBody } from "./SessionPeekModal.css";

interface SessionPeekModalProps {
  session: Session;
  onClose: () => void;
}

export function SessionPeekModal({ session, onClose }: SessionPeekModalProps) {
  // Optional: also rendered outside PaneTilingContainer (backlog detail page).
  const headerRef = useRef<HTMLDivElement>(null);
  const backlogEntry = useContext(PaneContext)?.backlogIndex.get(session.id);

  // Window capture runs before Radix's document-level Escape, so the terminal inside never sees the key and
  // this is the only close call (stopPropagation keeps Radix from dispatching a second one).
  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      // A dialog opened from inside the peek (shell, workspace, tags) owns its own Escape.
      const nested = e.target instanceof Element && e.target.closest('[aria-labelledby][data-state="open"]');
      if (e.key === "Escape" && (!nested || nested.contains(headerRef.current))) {
        e.stopPropagation();
        onClose();
      }
    }
    window.addEventListener("keydown", handleKeyDown, { capture: true });
    return () => window.removeEventListener("keydown", handleKeyDown, { capture: true });
  }, [onClose]);

  return (
    <ModalFrame onClose={onClose} size="full" testIds={{ overlay: "session-peek-overlay" }}>
        <div className={modalHeader} ref={headerRef}>
          <ModalHeading className={modalTitle}>{session.title}</ModalHeading>
          <span className={peekBadge}>Peek</span>
          <BacklogOriginBadge entry={backlogEntry} compact />
          {// analytics-exempt
          <button
            className={closeButton}
            onClick={onClose}
            aria-label="Close peek modal"
          >
            ✕
          </button>}
        </div>
        <div className={modalBody}>
          <SessionDetail
            session={session}
            onClose={onClose}
            embedded={true}
            initialTab="terminal"
            backlogItemId={backlogEntry?.itemId}
            backlogEntry={backlogEntry}
          />
        </div>
    </ModalFrame>
  );
}
