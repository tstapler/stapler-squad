import { readFileSync } from "fs";
import { join } from "path";
import { AttentionReason } from "@/gen/session/v1/types_pb";
import { askKey, formatWaiting, sanitizeAskText, selectRowFields } from "../reviewRowFields";
import { NOW_MS, detectedAgo, makeApprovalItem, makeReviewItem } from "./queueFixtures";

describe("selectRowFields", () => {
  it("shows severity, the clamped command and waiting-since age for a hook-backed approval", () => {
    const f = selectRowFields(makeApprovalItem("s9", { risk_level: "high" }), NOW_MS);
    expect(f.kind).toBe("approval");
    expect(f.severity).toMatchObject({ abbr: "HIGH" });
    expect(f.ask).toEqual({ text: "rm -rf build/", source: "command" });
    expect(f.ageLabel).toBe("7m");
  });

  it("prefers the redacted server snippet over raw hook metadata", () => {
    const f = selectRowFields(makeApprovalItem("s9", {}, { askSnippet: "git push [redacted]" }), NOW_MS);
    expect(f.ask.text).toBe("git push [redacted]");
  });

  it("never renders unknown severity as Low", () => {
    const f = selectRowFields(makeApprovalItem("s9", { risk_level: "" }), NOW_MS);
    expect(f.severity?.label).toBe("Severity not recorded");
    expect(f.severity?.variant).toBe("unknown");
  });

  it("has no severity for non-approval rows", () => {
    expect(selectRowFields(makeReviewItem(), NOW_MS).severity).toBeNull();
  });

  it("prefers the server ask snippet over the context label, and falls back to context", () => {
    const withSnippet = makeReviewItem({ reason: AttentionReason.STALE, askSnippet: "No activity for 14m", context: "label" });
    expect(selectRowFields(withSnippet, NOW_MS).ask).toEqual({ text: "No activity for 14m", source: "snippet" });
    const onlyContext = makeReviewItem({ reason: AttentionReason.ERROR_STATE, context: "Build failed" });
    expect(selectRowFields(onlyContext, NOW_MS).ask.source).toBe("context");
    expect(selectRowFields(makeReviewItem({ reason: AttentionReason.ERROR_STATE }), NOW_MS).ask).toEqual({ text: "", source: "none" });
  });

  it("shows the agent's last message as source message for idle, complete and question rows", () => {
    for (const reason of [AttentionReason.IDLE, AttentionReason.TASK_COMPLETE, AttentionReason.INPUT_REQUIRED]) {
      const f = selectRowFields(makeReviewItem({ reason, askSnippet: "Fixed it. Open a PR?", context: "Claude turn complete" }), NOW_MS);
      expect(f.ask).toEqual({ text: "Fixed it. Open a PR?", source: "message" });
    }
  });

  it("never shows the detector pattern text for an idle or complete row without a message; it shows a status", () => {
    const pattern = "Claude turn complete \u2014 '<PastTenseVerb> for <duration>' format";
    for (const reason of [AttentionReason.IDLE, AttentionReason.TASK_COMPLETE]) {
      const f = selectRowFields(makeReviewItem({ reason, context: pattern }), NOW_MS);
      expect(f.ask.source).toBe("status");
      expect(f.ask.text).not.toContain("PastTenseVerb");
    }
  });

  it("maps each reason to a kind and an unknown reason to a neutral label", () => {
    const kinds = new Map<AttentionReason, string>([
      [AttentionReason.INPUT_REQUIRED, "question"], [AttentionReason.ERROR_STATE, "error"],
      [AttentionReason.STALE, "stuck"], [AttentionReason.TASK_COMPLETE, "done"],
      [AttentionReason.UNCOMMITTED_CHANGES, "commit"], [AttentionReason.IDLE, "idle"],
    ]);
    for (const [reason, kind] of kinds) expect(selectRowFields(makeReviewItem({ reason }), NOW_MS).kind).toBe(kind);
    expect(selectRowFields(makeReviewItem({ reason: 99 as AttentionReason }), NOW_MS).kindLabel).toBe("Needs attention");
  });

  it("measures age from detectedAt, never from lastActivity, and never goes negative", () => {
    const item = makeReviewItem({ detectedAt: detectedAgo(-30), lastActivity: detectedAgo(9999) });
    expect(selectRowFields(item, NOW_MS).waitingSeconds).toBe(0);
  });

  it("reports a diff chip only when a count is nonzero", () => {
    expect(selectRowFields(makeReviewItem({ diffStats: { added: 0, removed: 0 } as never }), NOW_MS).diff).toBeNull();
    expect(selectRowFields(makeReviewItem({ diffStats: { added: 3, removed: 1 } as never }), NOW_MS).diff).toEqual({ added: 3, removed: 1 });
  });
});

describe("formatWaiting", () => {
  it.each([[0, "<1m"], [59, "<1m"], [60, "1m"], [3599, "59m"], [3600, "1h"], [86399, "23h"], [86400, "1d"]])("%i s -> %s", (s, label) => {
    expect(formatWaiting(s)).toBe(label);
  });
});

describe("ask text sanitizing", () => {
  it("drops bidi overrides, zero-width and escape runes and collapses newlines", () => {
    expect(sanitizeAskText("rm\u202E -rf\u200B /\u001b[31m\nfoo\t bar")).toBe("rm -rf /[31m foo bar");
  });

  it("sanitizes the raw metadata fallback that never passed the server sanitizer", () => {
    const f = selectRowFields(makeApprovalItem("s1", { tool_input_command: "ls \u202Etxt.exe\nrm x" }), NOW_MS);
    expect(f.ask.text).toBe("ls txt.exe rm x");
  });
});

describe("ask text hardening", () => {
  it("strips invisible fillers that are not control or format runes", () => {
    expect(sanitizeAskText("a\u3164\u2800b")).toBe("ab");
  });

  it("does not fall back to raw metadata commands for non-approval items", () => {
    const item = makeReviewItem({ reason: AttentionReason.STALE, metadata: { tool_input_command: "curl secret" } });
    expect(selectRowFields(item, NOW_MS).ask.text).toBe("");
  });
});

describe("askKey", () => {
  it("changes with the approval id and the queue entry time", () => {
    const a = makeApprovalItem("s1");
    expect(askKey(a)).toBe(askKey(makeApprovalItem("s1")));
    expect(askKey(a)).not.toBe(askKey(makeApprovalItem("s1", { pending_approval_id: "appr-new" })));
    expect(askKey(a)).not.toBe(askKey(makeApprovalItem("s1", {}, { detectedAt: detectedAgo(5) })));
  });
});

describe("ask text golden vectors shared with the server", () => {
  // server/adapters/review_ask_snippet_test.go reads the same file against Go's oneLine.
  const file = join(__dirname, "../../../../../../server/adapters/testdata/ask_sanitize_vectors.json");
  const { vectors } = JSON.parse(readFileSync(file, "utf8")) as { vectors: { name: string; in: string; out: string }[] };

  it("has vectors", () => expect(vectors.length).toBeGreaterThan(10));
  it.each(vectors.map((v) => [v.name, v.in, v.out]))("%s", (_name, input, output) => {
    expect(sanitizeAskText(input)).toBe(output);
  });
});
