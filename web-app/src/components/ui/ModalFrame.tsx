"use client";
import * as Dialog from "@radix-ui/react-dialog";
import { useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";
import { frameOverlay, frameSize, frameVariant } from "./ModalFrame.css";

export type ModalFrameVariant = "dialog" | "sheet" | "drawer" | "drawer-left";
export type ModalFrameSize = keyof typeof frameSize;

export interface ModalFrameProps {
  /** Dismissal (Escape, backdrop click) and any close button the caller renders call this. */
  onClose: () => void;
  /** Defaults to true: callers that conditionally mount (`{open && <X />}`) never pass it. */
  open?: boolean;
  /** `dialog` is centered, `sheet` anchors to the bottom edge, `drawer` slides from the right (`drawer-left`: left). Default `dialog`. */
  variant?: ModalFrameVariant;
  /** Max width of a `dialog` (sheet and drawer ignore it). Default `md`. */
  size?: ModalFrameSize;
  /** `alertdialog` for confirmations of dangerous actions. */
  role?: "dialog" | "alertdialog";
  /** Visually hidden accessible name. Omit when the children render a `ModalHeading`. */
  label?: string;
  /** Set when the children render a `ModalBlurb`; it becomes the dialog's accessible description. */
  described?: boolean;
  /** When false, Escape and backdrop click do nothing (e.g. while a request is in flight). Default true. */
  dismissible?: boolean;
  /** `initial`: focused on open instead of the first tabbable element. `restore`: focused on close instead of the opener. */
  focus?: { initial?: RefObject<HTMLElement | null>; restore?: RefObject<HTMLElement | null> };
  /** Extra classes for the panel; style the inner chrome (header, body, footer), not the surface. */
  className?: string;
  /** data-testid values for the panel and the backdrop. */
  testIds?: { panel?: string; overlay?: string };
  children: ReactNode;
}

const VARIANT_KEY = { dialog: "dialog", sheet: "sheet", drawer: "drawerRight", "drawer-left": "drawerLeft" } as const;

const srOnly: React.CSSProperties = {
  position: "absolute",
  width: 1,
  height: 1,
  padding: 0,
  margin: -1,
  overflow: "hidden",
  clipPath: "inset(50%)",
  whiteSpace: "nowrap",
  border: 0,
};

/**
 * The one modal/dialog/drawer/sheet surface. Radix supplies the focus trap, focus restore, Escape, backdrop
 * dismissal, body scroll lock, portal and aria-modal; this adds the visible-area placement (`viewportOverlay`),
 * size and placement variants, reduced-motion-safe animation and the named z-index slots.
 * See docs/how-to/add-a-modal.md.
 */
export function ModalFrame({
  onClose,
  open = true,
  variant = "dialog",
  size = "md",
  role = "dialog",
  label,
  described = false,
  dismissible = true,
  focus,
  className,
  testIds,
  children,
}: ModalFrameProps) {
  // Radix only restores focus to a <Trigger>; these modals mount conditionally, so remember the opener ourselves.
  const opener = useRef<Element | null>(null);
  // Layout effects run before Radix's passive focus move, so activeElement is still the opener here.
  useLayoutEffect(() => {
    if (open) opener.current = document.activeElement;
  }, [open]);
  const variantKey = VARIANT_KEY[variant];
  const panelClass = [frameVariant[variantKey], variant === "dialog" ? frameSize[size] : null, className].filter(Boolean).join(" ");
  const block = (event: Event) => {
    if (!dismissible) event.preventDefault();
  };
  // An open combobox/listbox popup owns Escape (it closes the popup first), as in the ARIA authoring practices.
  const blockEscape = (event: KeyboardEvent) => {
    const owner = event.target instanceof Element && event.target.closest('[aria-expanded="true"][aria-haspopup], [role="combobox"][aria-expanded="true"]');
    if (!dismissible || owner) event.preventDefault();
  };
  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className={frameOverlay} data-testid={testIds?.overlay} />
        <Dialog.Content
          role={role}
          aria-modal="true"
          className={panelClass}
          data-testid={testIds?.panel}
          {...(described ? {} : { "aria-describedby": undefined })}
          onEscapeKeyDown={blockEscape}
          onPointerDownOutside={block}
          onInteractOutside={block}
          onOpenAutoFocus={(event) => {
            if (focus?.initial?.current) {
              event.preventDefault();
              focus.initial.current.focus();
            }
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            const restore = focus?.restore?.current;
            if (restore instanceof HTMLElement && restore.isConnected) return restore.focus();
            // A pick handler may already have moved focus elsewhere (e.g. into a terminal); do not pull it back.
            const active = document.activeElement;
            if (active && active !== document.body && active !== opener.current) return;
            const target = opener.current;
            if (target instanceof HTMLElement && target.isConnected) target.focus();
          }}
        >
          {label != null && <Dialog.Title style={srOnly}>{label}</Dialog.Title>}
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

/** The dialog's visible accessible name (Radix wires aria-labelledby). Pass the caller's own title class. */
export const ModalHeading = Dialog.Title;
/** A visible description (use `asChild` to wrap your own element); needs `described` on the frame. */
export const ModalBlurb = Dialog.Description;
