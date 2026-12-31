"use client";
// analytics-exempt
// +feature: ui-modal
// E2E fixture for ModalFrame (tests/e2e/modal-frame.spec.ts): one opener per variant, each holding an input.
import { useRef, useState } from "react";
import { ModalFrame, ModalHeading, type ModalFrameVariant } from "@/components/ui/ModalFrame";

const VARIANTS: ModalFrameVariant[] = ["dialog", "sheet", "drawer", "drawer-left"];

export default function ModalFramePage() {
  const [open, setOpen] = useState<ModalFrameVariant | null>(null);
  const [closes, setCloses] = useState(0);
  const field = useRef<HTMLInputElement>(null);
  return (
    <main style={{ padding: 16, minHeight: "200vh" }}>
      <p data-testid="modal-frame-closes">{closes}</p>
      {VARIANTS.map((variant) => (
        // analytics-exempt
        <button key={variant} type="button" data-testid={`open-${variant}`} onClick={() => setOpen(variant)}>
          Open {variant}
        </button>
      ))}
      {open && (
        <ModalFrame
          variant={open}
          focus={{ initial: field }}
          testIds={{ panel: "modal-frame-panel", overlay: "modal-frame-backdrop" }}
          onClose={() => {
            setOpen(null);
            setCloses((n) => n + 1);
          }}
        >
          <div style={{ padding: 16, overflowY: "auto", flex: 1, minHeight: 0 }}>
            <ModalHeading>{open} fixture</ModalHeading>
            <input ref={field} data-testid="modal-frame-input" aria-label="Fixture input" />
            {// analytics-exempt
            <button type="button" data-testid="modal-frame-done" onClick={() => setOpen(null)}>
              Done
            </button>}
          </div>
        </ModalFrame>
      )}
    </main>
  );
}
