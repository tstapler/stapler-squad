"use client";

import { useEffect, useRef, type ReactNode } from "react";
import * as s from "./account.css";

const FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]),select,textarea,[tabindex]:not([tabindex="-1"])';

interface ModalDialogProps {
  /** `id` of the heading inside `children` that names the dialog. */
  titleId: string;
  onClose: () => void;
  /** False while a request is in flight: Escape and an overlay click then do nothing. */
  canClose?: boolean;
  children: ReactNode;
}

/**
 * Overlay + dialog with Escape, an overlay-click close, a Tab focus trap, and focus returned to the opener on unmount.
 * `onClose` may change every render; the latest one is used.
 */
export function ModalDialog({ titleId, onClose, canClose = true, children }: ModalDialogProps) {
  const dialogRef = useRef<HTMLDivElement>(null);
  const latest = useRef({ onClose, canClose });
  latest.current = { onClose, canClose };

  useEffect(() => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const dialog = dialogRef.current;
    dialog?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && latest.current.canClose) {
        e.preventDefault();
        latest.current.onClose();
      } else if (e.key === "Tab" && dialog) {
        const items = Array.from(dialog.querySelectorAll<HTMLElement>(FOCUSABLE));
        const first = items[0] ?? dialog;
        const last = items[items.length - 1] ?? dialog;
        const active = document.activeElement;
        if (!dialog.contains(active)) {
          e.preventDefault();
          (e.shiftKey ? last : first).focus();
        } else if (e.shiftKey && (active === first || active === dialog)) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && active === last) {
          e.preventDefault();
          first.focus();
        }
      }
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      if (opener?.isConnected) opener.focus();
    };
  }, []);

  return (
    <div className={s.modalOverlay} onClick={(e) => e.target === e.currentTarget && canClose && onClose()}>
      <div ref={dialogRef} className={s.modal} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}>
        {children}
      </div>
    </div>
  );
}
