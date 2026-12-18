import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { sanitizeAskText, selectRowFields, type RowFields, type RowKind } from "./reviewRowFields";

export interface AskPanelContent {
  kind: RowKind;
  kindLabel: string;
  /** Short label above the ask text, per reason. */
  heading: string;
  text: string;
  /** Commands and file paths read as code; questions and labels as prose. */
  monospace: boolean;
  /** The server cut the command at its length cap: the operator must not treat the text as complete. */
  truncated: boolean;
  severity: RowFields["severity"];
  ageLabel: string;
  details: { label: string; value: string }[];
}

const HEADINGS: Record<RowKind, string> = {
  approval: "Wants to run",
  question: "Agent asks",
  stuck: "Why it is here",
  error: "What failed",
  idle: "Last message",
  done: "Last message",
  commit: "Uncommitted changes",
  other: "Needs attention",
};

/** Pure per-reason content for the ask panel, built on the row field selector so list and detail agree. */
export function selectAskPanelContent(item: ReviewItem, nowMs: number): AskPanelContent {
  const f = selectRowFields(item, nowMs);
  const meta = item.metadata ?? {};
  const details = [
    { label: "Directory", value: item.workingDir || item.path || "" },
    { label: "Branch", value: item.branch ?? "" },
    { label: "Tool", value: f.hasApproval ? meta["tool_name"] ?? "" : "" },
    { label: "Why flagged", value: f.hasApproval ? (meta["escalation_reason_category"] ?? "").replace(/_/g, " ") : "" },
  ].map((d) => ({ ...d, value: sanitizeAskText(d.value) })).filter((d) => d.value);
  return {
    kind: f.kind,
    kindLabel: f.kindLabel,
    heading: f.ask.source !== "message" && (f.kind === "idle" || f.kind === "done" || f.kind === "question") ? "Status" : HEADINGS[f.kind],
    text: f.ask.text,
    monospace: f.ask.source === "command",
    truncated: f.hasApproval && f.ask.text.endsWith("…"),
    severity: f.severity,
    ageLabel: f.ageLabel,
    details,
  };
}
