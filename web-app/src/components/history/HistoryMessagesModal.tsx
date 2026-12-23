"use client";

import { useMemo } from "react";
import type { ClaudeMessage } from "@/gen/session/v1/session_pb";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { formatDate } from "@/lib/utils/timestamp";
import * as styles from "./HistoryMessagesModal.css";

interface HistoryMessagesModalProps {
  open: boolean;
  messages: ClaudeMessage[];
  messageSearchQuery: string;
  onSearchChange: (query: string) => void;
  onClose: () => void;
}

export function HistoryMessagesModal({
  open,
  messages,
  messageSearchQuery,
  onSearchChange,
  onClose,
}: HistoryMessagesModalProps) {
  // Filter messages in modal
  const filteredMessages = useMemo(() => {
    if (!messageSearchQuery) return messages;
    const query = messageSearchQuery.toLowerCase();
    return messages.filter(msg =>
      msg.content.toLowerCase().includes(query)
    );
  }, [messages, messageSearchQuery]);

  if (!open) return null;

  return (
    <ModalFrame onClose={onClose} size="xl" testIds={{ panel: "history-messages-modal", overlay: "history-messages-overlay" }}>
        {/* Modal Header */}
        <div className={styles.modalHeader}>
          <ModalHeading className={styles.modalTitle}>
            Conversation Messages ({filteredMessages.length}
            {messageSearchQuery && ` of ${messages.length}`})
          </ModalHeading>
          <div className={styles.messageSearchContainer}>
            <input
              type="text"
              placeholder="Search in messages..."
              value={messageSearchQuery}
              onChange={(e) => onSearchChange(e.target.value)}
              className={styles.messageSearchInput}
            />
            {messageSearchQuery && (
              <button
                onClick={() => onSearchChange("")}
                className="btn btn-ghost btn-sm"
              >{/* analytics-exempt */}
                Clear
              </button>
            )}
          </div>
          {// analytics-exempt
          <button
            onClick={onClose}
            className={styles.modalCloseButton}
            aria-label="Close messages dialog"
          >
            ✕
          </button>}
        </div>

        {/* Messages List */}
        <div className={styles.modalContent}>
          {filteredMessages.length === 0 && messageSearchQuery ? (
            <div className={styles.emptyStateContainer}>
              <div className={styles.emptyStateIcon}>🔍</div>
              <h3 className={styles.emptyStateTitle}>No messages match &quot;{messageSearchQuery}&quot;</h3>
              <button
                onClick={() => onSearchChange("")}
                className={styles.linkButton}
              >{/* analytics-exempt */}
                Clear search
              </button>
            </div>
          ) : (
            filteredMessages.map((msg, idx) => (
              <div
                key={idx}
                className={msg.role === "user" ? styles.messageUser : styles.messageAssistant}
              >
                <div className={styles.messageHeader}>
                  <div
                    style={{
                      fontWeight: "600",
                      color: msg.role === "user" ? "var(--primary)" : "var(--text-secondary)",
                      textTransform: "capitalize",
                    }}
                  >
                    {msg.role}
                  </div>
                  <div className="text-muted" style={{ fontSize: "12px" }}>
                    {formatDate(msg.timestamp)}
                  </div>
                </div>
                <div className={styles.messageContent}>
                  {msg.content}
                </div>
                {msg.model && (
                  <div
                    className="text-muted"
                    style={{
                      fontSize: "11px",
                      marginTop: "8px",
                      fontFamily: "monospace",
                    }}
                  >
                    Model: {msg.model}
                  </div>
                )}
              </div>
            ))
          )}
        </div>
    </ModalFrame>
  );
}
