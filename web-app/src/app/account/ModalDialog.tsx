"use client";

import type { ReactNode } from "react";
import { ModalFrame } from "@/components/ui/ModalFrame";
import * as s from "./account.css";

interface ModalDialogProps {
  onClose: () => void;
  /** False while a request is in flight: Escape and an overlay click then do nothing. */
  canClose?: boolean;
  /** Render a `ModalHeading` inside to name the dialog. */
  children: ReactNode;
}

/** The account page's dialog: a `ModalFrame` with the page's padded, scrolling body. */
export function ModalDialog({ onClose, canClose = true, children }: ModalDialogProps) {
  return (
    <ModalFrame onClose={onClose} dismissible={canClose} size="sm" testIds={{ panel: "account-dialog", overlay: "account-dialog-overlay" }}>
      <div className={s.modal}>{children}</div>
    </ModalFrame>
  );
}
