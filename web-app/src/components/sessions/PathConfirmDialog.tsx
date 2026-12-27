"use client";

import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";

interface PathConfirmDialogProps {
  path: string;
  onCancel: () => void;
  onConfirm: () => void;
}

// Directory mode with a non-existent path: confirm before creating it and running
// `git init`. ModalFrame portals to document.body above the Omnibar overlay.
export function PathConfirmDialog({
  path,
  onCancel,
  onConfirm,
}: PathConfirmDialogProps) {
  return (
    <ModalFrame onClose={onCancel} size="sm" testIds={{ panel: "path-confirm-dialog" }}>
      <div style={{ padding: "24px", overflowY: "auto", flex: 1, minHeight: 0 }}>
        <ModalHeading style={{ fontWeight: 600, fontSize: "1rem", margin: "0 0 8px" }}>
          Create directory?
        </ModalHeading>
        <div
          style={{
            fontSize: "0.875rem",
            color: "var(--text-secondary)",
            marginBottom: "16px",
          }}
        >
          The path{" "}
          <code style={{ fontFamily: "monospace", padding: "0 4px" }}>
            {path}
          </code>{" "}
          does not exist. Create it and initialize a git repository?
        </div>
        <div
          style={{ display: "flex", gap: "8px", justifyContent: "flex-end" }}
        >
          {// analytics-exempt
          <button
            type="button"
            style={{
              padding: "6px 14px",
              fontSize: "0.875rem",
              borderRadius: "6px",
              border: "1px solid var(--border-color)",
              background: "transparent",
              color: "var(--text-primary)",
              cursor: "pointer",
            }}
            onClick={onCancel}
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            type="button"
            style={{
              padding: "6px 14px",
              fontSize: "0.875rem",
              borderRadius: "6px",
              border: "none",
              background: "var(--primary)",
              color: "var(--primary-text)",
              cursor: "pointer",
            }}
            onClick={onConfirm}
          >
            Create &amp; Open
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
