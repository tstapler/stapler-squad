"use client";

import type { ReactNode, RefObject } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { dialogBody, dialogHeading } from "./SessionActionDialog.css";

interface SessionActionDialogProps {
  title: string;
  onClose: () => void;
  /** Where focus lands on close; the overflow trigger stays mounted when its menu item has gone. */
  restoreFocusRef: RefObject<HTMLElement | null>;
  /** First focused element; defaults to the first tabbable. */
  initialFocusRef?: RefObject<HTMLElement | null>;
  /** False while a request is in flight: Escape and a backdrop tap do nothing. */
  dismissible?: boolean;
  role?: "dialog" | "alertdialog";
  children: ReactNode;
}

/**
 * A SessionCard action dialog (restart, archive, delete, checkpoint, steer...) on `ModalFrame`.
 * Wrapped in `StopPortalBubbling` so the portaled backdrop and panel do not reach the clickable SessionCard.
 */
/** Keeps React click/keydown events from a portaled dialog away from the clickable SessionCard that renders it. */
export function StopPortalBubbling({ children }: { children: ReactNode }) {
  return (
    // analytics-exempt
    <div style={{ display: "contents" }} onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
      {children}
    </div>
  );
}

export function SessionActionDialog({ title, onClose, restoreFocusRef, initialFocusRef, dismissible = true, role, children }: SessionActionDialogProps) {
  return (
    <StopPortalBubbling>
      <ModalFrame onClose={onClose} size="sm" role={role} dismissible={dismissible} focus={{ initial: initialFocusRef, restore: restoreFocusRef }}>
        <div className={dialogBody}>
          <ModalHeading className={dialogHeading}>{title}</ModalHeading>
          {children}
        </div>
      </ModalFrame>
    </StopPortalBubbling>
  );
}
