"use client";
// +feature: backlog:file-browser-modal

import { useMemo, useState } from "react";
import type { RefObject } from "react";
import { FileTree } from "@/components/sessions/FileTree";
import { FileContentViewer } from "@/components/sessions/FileContentViewer";
import { getApiBaseUrl } from "@/lib/config";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { useSessionVcs } from "@/lib/hooks/useSessionVcs";
import { buildGitStatusMap } from "@/lib/utils/gitStatus";
import {
  shell,
  modalHeader,
  modalTitle,
  modalLabel,
  closeButton,
  modalBody,
  treePane,
  contentPane,
  openTerminalLink,
} from "./BacklogFileBrowserModal.css";

interface BacklogFileBrowserModalProps {
  sessionId: string;
  sessionTitle?: string;
  onClose: () => void;
  triggerRef?: RefObject<HTMLElement | null>;
}

/**
 * Lets a user click through a backlog work session's worktree files and
 * directories in-app, rather than only copying the worktree path. Embeds
 * FileTree + FileContentViewer directly (not FilesTab) since those two have
 * no dependency on SessionVcsContext/session tab-switching state — see
 * FileTree.tsx / FileContentViewer.tsx prop signatures.
 */
export function BacklogFileBrowserModal({ sessionId, sessionTitle, onClose, triggerRef }: BacklogFileBrowserModalProps) {
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const baseUrl = getApiBaseUrl();

  // Own lightweight VCS status fetch — this modal has no SessionVcsProvider ancestor.
  const { status } = useSessionVcs(sessionId, baseUrl);
  const gitStatusMap = useMemo(() => {
    if (!status) return new Map<string, string>();
    const { stagedFiles, unstagedFiles, untrackedFiles } = status;
    return buildGitStatusMap([...stagedFiles, ...unstagedFiles, ...untrackedFiles]);
  }, [status]);

  return (
    <ModalFrame onClose={onClose} size="xl" focus={{ restore: triggerRef }} testIds={{ panel: "file-browser-modal" }}>
      <div className={shell}>
        <div className={modalHeader}>
          <ModalHeading className={modalTitle}>{sessionTitle ?? sessionId}</ModalHeading>
          <span className={modalLabel}>Files</span>
          <a
            className={openTerminalLink}
            href={`/?session=${sessionId}`}
            title="Open session in terminal"
          >
            Open in Terminal ↗
          </a>
          <button className={closeButton} onClick={onClose} aria-label="Close file browser">{/* analytics-exempt */}
            ✕
          </button>
        </div>
        <div className={modalBody}>
          <div className={treePane}>
            <FileTree
              sessionId={sessionId}
              baseUrl={baseUrl}
              selectedPath={selectedPath}
              onFileSelect={setSelectedPath}
              gitStatusMap={gitStatusMap}
            />
          </div>
          <div className={contentPane}>
            <FileContentViewer sessionId={sessionId} filePath={selectedPath} baseUrl={baseUrl} />
          </div>
        </div>
      </div>
    </ModalFrame>
  );
}
