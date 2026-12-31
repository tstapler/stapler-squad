"use client";

import { useState, useRef, useEffect, type KeyboardEvent, type RefObject } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { generateUniqueName } from "@/utils/sessionNameUtils";
import * as styles from "./ResumeSessionModal.css";

interface ResumeSessionModalProps {
  session: Session;
  sessions: Session[];
  onConfirm: (updates: { title: string; tags: string[] }) => Promise<void> | void;
  onCancel: () => void;
  triggerRef?: RefObject<HTMLElement | null>;
}

export function ResumeSessionModal({
  session,
  sessions,
  onConfirm,
  onCancel,
  triggerRef,
}: ResumeSessionModalProps) {
  const titleInputRef = useRef<HTMLInputElement>(null);

  // Compute conflict detection once at mount
  const [initialState] = useState(() => {
    const otherNames = sessions
      .filter((s) => s.id !== session.id)
      .map((s) => s.title);
    const hasConflict = otherNames.includes(session.title);
    const suggestedTitle = hasConflict
      ? generateUniqueName(session.title, otherNames)
      : session.title;
    return { hasConflict, originalTitle: session.title, suggestedTitle };
  });

  const [title, setTitle] = useState(initialState.suggestedTitle);
  const [tags, setTags] = useState<string[]>([...(session.tags || [])]);
  const [tagInput, setTagInput] = useState("");
  const [tagError, setTagError] = useState<string | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);

  // Auto-focus the title input on mount
  useEffect(() => {
    titleInputRef.current?.focus();
    titleInputRef.current?.select();
  }, []);

  const handleAddTag = () => {
    const trimmed = tagInput.trim();
    if (!trimmed) {
      setTagError("Tag cannot be empty");
      return;
    }
    if (tags.includes(trimmed)) {
      setTagError("Tag already exists");
      return;
    }
    setTags([...tags, trimmed]);
    setTagInput("");
    setTagError(null);
  };

  const handleRemoveTag = (tagToRemove: string) => {
    setTags(tags.filter((t) => t !== tagToRemove));
    setTagError(null);
  };

  const handleTagInputKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      handleAddTag();
    }
  };

  const handleTitleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      handleSubmit();
    }
  };

  const handleSubmit = async () => {
    if (!title.trim() || isSubmitting) return;
    setIsSubmitting(true);
    try {
      await onConfirm({ title: title.trim(), tags });
    } catch {
      setIsSubmitting(false);
    }
  };

  return (
    <ModalFrame
      onClose={onCancel}
      dismissible={!isSubmitting}
      focus={{ initial: titleInputRef, restore: triggerRef }}
      testIds={{ overlay: "resume-modal-overlay" }}
    >
        <div className={styles.header}>
          <ModalHeading className={styles.title}>Resume Session</ModalHeading>
          <p className={styles.subtitle}>
            Edit session details before resuming
          </p>
        </div>

        <div className={styles.body}>
          {/* Editable title */}
          <div className={styles.fieldGroup}>
            <label className={styles.fieldLabel} htmlFor="resume-title">
              Session Title
            </label>
            <input
              id="resume-title"
              ref={titleInputRef}
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              onKeyDown={handleTitleKeyDown}
              placeholder="Session title"
              className={styles.titleInput}
            />
            {initialState.hasConflict && (
              <span className={styles.conflictHint}>
                &ldquo;{initialState.originalTitle}&rdquo; is already in use.
                Suggested: &ldquo;{initialState.suggestedTitle}&rdquo;
              </span>
            )}
          </div>

          {/* Editable tags */}
          <div className={styles.tagsSection}>
            <label className={styles.fieldLabel}>Tags</label>
            <div className={styles.tagInputRow}>
              <input
                type="text"
                value={tagInput}
                onChange={(e) => setTagInput(e.target.value)}
                onKeyDown={handleTagInputKeyDown}
                placeholder="Add a tag..."
                className={styles.tagInput}
              />
              {// analytics-exempt
              <button
                onClick={handleAddTag}
                className={styles.addTagButton}
                type="button"
              >
                Add
              </button>}
            </div>
            {tagError && <p className={styles.tagError}>{tagError}</p>}
            {tags.length === 0 ? (
              <p className={styles.emptyTags}>No tags</p>
            ) : (
              <div className={styles.tagsList}>
                {tags.map((tag) => (
                  <div key={tag} className={styles.tagItem}>
                    <span className={styles.tagText}>{tag}</span>
                    {// analytics-exempt
                    <button
                      onClick={() => handleRemoveTag(tag)}
                      className={styles.removeTagButton}
                      title={`Remove tag "${tag}"`}
                      aria-label={`Remove tag ${tag}`}
                      type="button"
                    >
                      ×
                    </button>}
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Read-only context */}
          <div className={styles.contextSection}>
            <label className={styles.fieldLabel}>Session Context</label>
            <div className={styles.contextGrid}>
              {session.branch && (
                <div className={styles.contextRow}>
                  <span className={styles.contextLabel}>Branch:</span>
                  <span className={styles.contextValue}>{session.branch}</span>
                </div>
              )}
              {session.program && (
                <div className={styles.contextRow}>
                  <span className={styles.contextLabel}>Program:</span>
                  <span className={styles.contextValue}>
                    {session.program}
                  </span>
                </div>
              )}
              {session.existingDir && (
                <div className={styles.contextRow}>
                  <span className={styles.contextLabel}>Path:</span>
                  <span className={styles.contextValue} title={session.existingDir}>
                    {session.existingDir}
                  </span>
                </div>
              )}
            </div>
          </div>
        </div>

        <div className={styles.footer}>
          {// analytics-exempt
          <button
            onClick={onCancel}
            className={styles.cancelButton}
            disabled={isSubmitting}
            type="button"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            onClick={handleSubmit}
            className={styles.resumeButton}
            disabled={!title.trim() || isSubmitting}
            type="button"
          >
            {isSubmitting ? "Resuming..." : "Resume Session"}
          </button>}
        </div>
    </ModalFrame>
  );
}
