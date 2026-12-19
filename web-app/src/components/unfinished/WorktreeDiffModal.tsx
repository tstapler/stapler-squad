"use client";

import { useState, useEffect, useCallback } from "react";
import { createClient } from "@connectrpc/connect";
import { getConnectTransport } from "@/lib/api/transport";
import { UnfinishedWorkService } from "@/gen/session/v1/unfinished_pb";
import { DiffRenderer } from "@/components/shared/DiffRenderer";
import { ModalFrame } from "@/components/ui/ModalFrame";
import * as styles from "./WorktreeDiffModal.css";

interface WorktreeDiffModalProps {
  repoPath: string;
  branch: string;
  repoName: string;
  onClose: () => void;
}

export function WorktreeDiffModal({ repoPath, branch, repoName, onClose }: WorktreeDiffModalProps) {
  const [content, setContent] = useState("");
  const [added, setAdded] = useState(0);
  const [removed, setRemoved] = useState(0);
  const [loading, setLoading] = useState(true);
  const [fetchError, setFetchError] = useState<string | null>(null);

  const fetchDiff = useCallback(async () => {
    setLoading(true);
    setFetchError(null);
    try {
      const client = createClient(
        UnfinishedWorkService,
        getConnectTransport(),
      );
      const res = await client.getWorktreeDiff({ repoPath, branch });
      if (res.error) {
        setFetchError(res.error);
      } else if (res.diffStats) {
        setContent(res.diffStats.content);
        setAdded(res.diffStats.added);
        setRemoved(res.diffStats.removed);
      } else {
        setContent("");
      }
    } catch (err) {
      setFetchError(err instanceof Error ? err.message : "Failed to load diff");
    } finally {
      setLoading(false);
    }
  }, [repoPath, branch]);

  useEffect(() => { fetchDiff(); }, [fetchDiff]);

  return (
    <ModalFrame onClose={onClose} size="xl" label={`Diff for ${repoName} / ${branch}`} testIds={{ panel: "worktree-diff-modal" }}>
      <div className={styles.modal}>
        <div className={styles.header}>
          <div style={{ overflow: "hidden" }}>
            <p className={styles.title}>{repoName} — {branch}</p>
            <p className={styles.subtitle}>{repoPath}</p>
          </div>
          <button className={styles.closeButton} onClick={onClose} aria-label="Close diff">{/* analytics-exempt */}✕</button>
        </div>

        <div className={styles.body}>
          {fetchError ? (
            <div style={{ padding: "2rem", color: "var(--error)", textAlign: "center" }}>{fetchError}</div>
          ) : (
            <DiffRenderer
              content={content}
              added={added}
              removed={removed}
              loading={loading}
              onRefresh={fetchDiff}
            />
          )}
        </div>
      </div>
    </ModalFrame>
  );
}
