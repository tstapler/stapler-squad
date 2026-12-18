import { AttentionReason } from "@/gen/session/v1/types_pb";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { getRiskLevelInfo } from "../SeverityBadge";

export type RowKind = "approval" | "question" | "error" | "stuck" | "idle" | "done" | "commit" | "other";
/** "message" is the agent's own last words; "status" is app-written text about the state; "context" is the detector label. */
export type AskSource = "command" | "snippet" | "message" | "status" | "context" | "none";

export interface RowFields {
  sessionId: string;
  title: string;
  kind: RowKind;
  kindLabel: string;
  /** Present only for hook-backed approvals; unknown severity reads "Severity not recorded", never Low. */
  severity: { label: string; abbr: string; variant: string } | null;
  ask: { text: string; source: AskSource };
  /** Seconds since the item entered the queue (`detectedAt`), not "Last Activity". */
  waitingSeconds: number;
  /** Compact waiting-since label: "<1m", "7m", "3h", "2d". */
  ageLabel: string;
  diff: { added: number; removed: number } | null;
  hasApproval: boolean;
}

const KINDS: Partial<Record<AttentionReason, { kind: RowKind; label: string }>> = {
  [AttentionReason.APPROVAL_PENDING]: { kind: "approval", label: "Approval" },
  [AttentionReason.INPUT_REQUIRED]: { kind: "question", label: "Question" },
  [AttentionReason.WAITING_FOR_USER]: { kind: "question", label: "Question" },
  [AttentionReason.ERROR_STATE]: { kind: "error", label: "Error" },
  [AttentionReason.STALE]: { kind: "stuck", label: "Stuck" },
  [AttentionReason.IDLE]: { kind: "idle", label: "Idle" },
  [AttentionReason.IDLE_TIMEOUT]: { kind: "idle", label: "Idle" },
  [AttentionReason.TASK_COMPLETE]: { kind: "done", label: "Complete" },
  [AttentionReason.UNCOMMITTED_CHANGES]: { kind: "commit", label: "Uncommitted" },
};

/** The row kind alone, for callers that need no clock. */
export function rowKind(item: ReviewItem): RowKind {
  return KINDS[item.reason]?.kind ?? "other";
}

export function formatWaiting(seconds: number): string {
  if (seconds < 60) return "<1m";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  return hours < 24 ? `${hours}h` : `${Math.floor(hours / 24)}d`;
}

// Go's unicode.IsSpace set: JS `\s` differs (it includes U+FEFF and lacks U+0085).
const GO_SPACE = /^[\t-\r\u0085\p{Z}]$/u;

/**
 * Strips control and format runes (ESC, bidi overrides, zero-width) and collapses whitespace, so ask text read
 * before Approve cannot be visually spoofed. Mirrors server/adapters/review_ask_snippet.go oneLine, pinned by the
 * shared vectors in server/adapters/testdata/ask_sanitize_vectors.json; applied here as well because the
 * raw-metadata fallback never passes through the server sanitizer.
 */
export function sanitizeAskText(raw: string): string {
  return raw
    .replace(/[\p{Cc}\p{Cf}\p{Z}\u115F\u1160\u3164\uFFA0\u2800]/gu, (c) => (GO_SPACE.test(c) ? " " : ""))
    .replace(/ +/g, " ")
    .trim();
}

/** Identity of the ask behind a row: changes when a new approval or a new queue entry replaces the old one. */
export function askKey(item: Pick<ReviewItem, "sessionId" | "reason" | "detectedAt" | "metadata">): string {
  return [item.sessionId, item.metadata?.["pending_approval_id"] ?? "", item.reason, item.detectedAt?.seconds ?? ""].join("|");
}

/** Kinds whose server snippet is the agent's last message, and the honest status shown when there is none. */
const MESSAGE_KINDS: ReadonlySet<RowKind> = new Set(["idle", "done", "question"]);
const IDLE_DONE_STATUS: Partial<Record<RowKind, string>> = {
  idle: "Idle. Waiting for your next instruction.",
  done: "Finished its turn. Waiting for your next instruction.",
};

function selectAsk(item: ReviewItem): RowFields["ask"] {
  const meta = item.metadata ?? {};
  const ask = (text: string, source: AskSource): RowFields["ask"] => ({ text: sanitizeAskText(text), source });
  // The server snippet is redacted; raw hook metadata is only a fallback for servers that predate it.
  if (item.askSnippet) {
    if (item.metadata?.["pending_approval_id"]) return ask(item.askSnippet, "command");
    return ask(item.askSnippet, MESSAGE_KINDS.has(rowKind(item)) ? "message" : "snippet");
  }
  // Raw metadata is unredacted, so it is trusted only for hook-backed approvals (the server snippet covers the rest).
  const command = item.metadata?.["pending_approval_id"] ? meta["tool_input_command"] || meta["tool_input_file"] : "";
  if (command) return ask(command, "command");
  // Idle and complete rows with no message get canned status text: their context is a detector pattern
  // label ("Claude turn complete - '<PastTenseVerb> for <duration>' format"), never the agent's words.
  const status = IDLE_DONE_STATUS[rowKind(item)];
  if (status) return { text: status, source: "status" };
  // Context is a detector pattern label for most reasons; it is still the only text left.
  if (item.context) return ask(item.context, "context");
  return { text: "", source: "none" };
}

/** Pure per-reason field selection for a dense row; `nowMs` is injected so tests need no clock. */
export function selectRowFields(item: ReviewItem, nowMs: number): RowFields {
  const known = KINDS[item.reason] ?? { kind: "other" as const, label: "Needs attention" };
  const hasApproval = !!item.metadata?.["pending_approval_id"];
  const detectedMs = item.detectedAt ? Number(item.detectedAt.seconds) * 1000 : nowMs;
  const waitingSeconds = Math.max(0, Math.floor((nowMs - detectedMs) / 1000));
  const risk = hasApproval ? getRiskLevelInfo(item.metadata?.["risk_level"] ?? "") : null;
  const added = item.diffStats?.added ?? 0;
  const removed = item.diffStats?.removed ?? 0;
  return {
    sessionId: item.sessionId,
    title: item.sessionName,
    kind: known.kind,
    kindLabel: known.label,
    severity: risk && { label: risk.label, abbr: risk.abbr, variant: risk.variant },
    ask: selectAsk(item),
    waitingSeconds,
    ageLabel: formatWaiting(waitingSeconds),
    diff: added > 0 || removed > 0 ? { added, removed } : null,
    hasApproval,
  };
}
