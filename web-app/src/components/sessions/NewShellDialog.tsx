"use client";
// +feature: shell-tabs

import { useState, useCallback, useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { RepoPathInput } from "@/components/ui/RepoPathInput";
import { addRecentShellCommand, getRecentShellCommands } from "@/lib/omnibar/recentShellCommands";
import * as styles from "./NewShellDialog.css";

interface NewShellDialogProps {
  onSubmit: (params: { name?: string; command?: string; workingDir?: string }) => Promise<void>;
  onCancel: () => void;
  defaultWorkingDir?: string;
}

export function NewShellDialog({ onSubmit, onCancel, defaultWorkingDir = "" }: NewShellDialogProps) {
  const [name, setName] = useState("");
  const [command, setCommand] = useState("");
  const [workingDir, setWorkingDir] = useState(defaultWorkingDir);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [recentCommands] = useState(() => getRecentShellCommands());

  const nameInputRef = useRef<HTMLInputElement>(null);

  const handleSubmit = useCallback(async (e: React.FormEvent) => {
    e.preventDefault();
    setIsSubmitting(true);
    setError(null);
    try {
      const trimmedCommand = command.trim();
      if (trimmedCommand) addRecentShellCommand(trimmedCommand);
      await onSubmit({
        name: name.trim() || undefined,
        command: trimmedCommand || undefined,
        workingDir: workingDir.trim() || undefined,
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to spawn shell");
    } finally {
      setIsSubmitting(false);
    }
  }, [onSubmit, name, command, workingDir]);

  return (
    <ModalFrame onClose={onCancel} size="sm" focus={{ initial: nameInputRef }} testIds={{ overlay: "new-shell-overlay" }}>
      <div className={styles.content}>
        <ModalHeading className={styles.title}>New Shell</ModalHeading>

        <form onSubmit={handleSubmit}>
          <div className={styles.fieldGroup}>
            <label htmlFor="shell-name" className={styles.label}>Name (optional)</label>
            <input
              ref={nameInputRef}
              id="shell-name"
              type="text"
              className={styles.input}
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder="e.g. dev server"
              autoComplete="off"
            />
          </div>

          <div className={styles.fieldGroup} style={{ marginTop: "12px" }}>
            <label htmlFor="shell-command" className={styles.label}>Command (optional)</label>
            <input
              id="shell-command"
              type="text"
              className={styles.input}
              value={command}
              onChange={e => setCommand(e.target.value)}
              placeholder="Defaults to $SHELL"
              autoComplete="off"
            />
            {recentCommands.length > 0 && !command && (
              <div className={styles.suggestions} data-testid="new-shell-recent-commands">
                {recentCommands.map(cmd => (
                  <button
                    key={cmd}
                    type="button"
                    className={styles.suggestionChip}
                    data-testid="new-shell-recent-command"
                    onClick={() => setCommand(cmd)}
                  >{/* analytics-exempt */}
                    {cmd}
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className={styles.fieldGroup} style={{ marginTop: "12px" }}>
            <label htmlFor="shell-working-dir" className={styles.label}>Working Directory (optional)</label>
            <RepoPathInput
              id="shell-working-dir"
              value={workingDir}
              onChange={setWorkingDir}
              placeholder="Defaults to session directory"
            />
          </div>

          {error && <p className={styles.errorText} style={{ marginTop: "8px" }}>{error}</p>}

          <div className={styles.actions}>
            {// analytics-exempt
            <button type="button" className={styles.cancelButton} onClick={onCancel} disabled={isSubmitting}>
              Cancel
            </button>}
            <button type="submit" className={styles.submitButton} disabled={isSubmitting}>
              {isSubmitting ? "Spawning..." : "Spawn Shell"}
            </button>
          </div>
        </form>
      </div>
    </ModalFrame>
  );
}
