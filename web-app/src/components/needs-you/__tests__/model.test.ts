import { allRows, choicesRow, dispositionRow, legacyWaiverRow, planRow, waiverRow } from "../fixtures";
import {
  MAX_ANSWER_TEXT,
  MAX_COMMENT,
  askAnswer,
  draftError,
  groupEntries,
  initialDraft,
  legacyAnswer,
  planSubmit,
  rowQuestions,
  storedResults,
  toggleChoice,
  typeText,
  type Question,
} from "../model";

const [waiveOne, keepOne] = rowQuestions(waiverRow);
const [ttl, followups, banner] = rowQuestions(choicesRow);
const [plan] = rowQuestions(planRow);

describe("preselection", () => {
  it("preselects only harmless recommendations", () => {
    expect(initialDraft(waiveOne).choices).toEqual([]);
    expect(initialDraft(plan).choices).toEqual([]);
    expect(initialDraft(keepOne).choices).toEqual(["keep"]);
    expect(initialDraft(followups).choices).toEqual(["Flaky test", "Leaked goroutine"]);
  });
});

describe("choices", () => {
  it("keeps one choice for single and excludes Not now from a multi selection", () => {
    const single = toggleChoice(ttl, initialDraft(ttl), "5 seconds");
    expect(single.choices).toEqual(["5 seconds"]);
    const none = toggleChoice(followups, initialDraft(followups), "not_now");
    expect(none.choices).toEqual(["not_now"]);
    expect(toggleChoice(followups, none, "Rename").choices).toEqual(["Rename"]);
    expect(toggleChoice(ttl, single, "5 seconds").choices).toEqual([]);
  });

  it("keeps an older row to one string: a choice or typed text", () => {
    const [q] = rowQuestions(legacyWaiverRow);
    const chosen = toggleChoice(q, { choices: [], text: "typed" }, "Keep it");
    expect(chosen).toEqual({ choices: ["Keep it"], text: "" });
    expect(legacyAnswer(typeText(q, chosen, "no, check it"))).toEqual({ answer: "no, check it", freeForm: true });
  });
});

describe("answers sent to SubmitAsk", () => {
  it("sends a skipped question as Not now, typed text as a comment only", () => {
    expect(askAnswer(waiveOne, { choices: [], text: " check my phone " })).toEqual({
      questionId: "ac1",
      choices: ["not_now"],
      text: "",
      comment: "check my phone",
    });
  });

  it("sends a text question's text without choices, or Not now when empty", () => {
    expect(askAnswer(banner, { choices: [], text: "Stale" })).toMatchObject({ choices: [], text: "Stale" });
    expect(askAnswer(banner, { choices: [], text: "  " })).toMatchObject({ choices: ["not_now"], text: "" });
  });

  it("requires a comment to send a plan back", () => {
    expect(draftError(plan, { choices: ["revise"], text: "" })).toMatch(/what to change/i);
    expect(draftError(plan, { choices: ["revise"], text: "split it" })).toBe("");
    expect(draftError(plan, { choices: ["approve"], text: "" })).toBe("");
  });
});

describe("planSubmit", () => {
  const withDrafts = (drafts: Record<string, string[]>) => (q: Question) => ({ choices: drafts[q.id] ?? [], text: "" });

  it("says what each choice will do and that skipped questions become Not now", () => {
    const questions = rowQuestions(waiverRow);
    expect(planSubmit(questions, withDrafts({ ac1: ["waive"] })).summary).toBe('Submit will: waive 1 criterion. 1 answered "Not now".');
  });

  it("says an older waiver choice waives", () => {
    const questions = rowQuestions(legacyWaiverRow);
    expect(planSubmit(questions, () => ({ choices: ["Waive criterion"], text: "" })).summary).toBe(
      "Submit will: waive what the waiver request names.",
    );
    expect(planSubmit(questions, () => ({ choices: ["Keep it"], text: "" })).summary).toBe("Submit will: send 1 answer.");
  });

  it("leaves a row nobody touched waiting", () => {
    const questions = [...rowQuestions(waiverRow), ...rowQuestions(legacyWaiverRow)];
    expect(planSubmit(questions, withDrafts({ ac1: ["waive"], ac3: ["keep"] })).summary).toBe(
      "Submit will: waive 1 criterion, keep 1 criterion. 1 left waiting.",
    );
  });

  it("calls typed text on a waiver a note that changes nothing", () => {
    const result = planSubmit(rowQuestions(waiverRow), (q) => ({ choices: [], text: q.id === "ac1" ? "please waive" : "" }));
    expect(result.summary).toContain("send 1 note that changes nothing");
    expect(result.summary).not.toContain("waive 1");
  });
});

describe("footer summary and limits", () => {
  const choose = (choices: string[], text = "") => () => ({ choices, text });

  it.each([
    [plan, "approve", "Submit will: approve the plan."],
    [plan, "revise", "Submit will: send the plan back."],
    [rowQuestions(dispositionRow)[0], "close", "Submit will: close the item."],
    [rowQuestions(dispositionRow)[0], "retry", "Submit will: retry the item."],
    [waiveOne, "keep", "Submit will: keep 1 criterion."],
    [ttl, "5 seconds", "Submit will: send 1 answer."],
    [ttl, "not_now", 'Submit will change nothing. 1 answered "Not now".'],
    [banner, "not_now", 'Submit will change nothing. 1 answered "Not now".'],
  ])("says what %#. %s will do", (q, value, summary) => {
    expect(planSubmit([q], choose([value])).summary).toBe(summary);
  });

  it("calls a comment without a choice a note", () => {
    expect(planSubmit([ttl], choose([], "later")).summary).toBe("Submit will: send 1 note that changes nothing.");
  });

  it.each([
    ["waive AC 2", "Submit will: waive the criteria your answer names."],
    ["close: waive criteria 1, 3 and 4.", "Submit will: waive the criteria your answer names."],
    ["do not waive AC 2", "Submit will: send 1 answer."],
    ["waive AC 4-2", "Submit will: send 1 answer."],
  ])("reads %j on an unmarked owner-action row as the server does", (text, summary) => {
    const [q] = rowQuestions({ ...legacyWaiverRow, questionText: "[Owner action] Flaky test", questionType: "short-answer" });
    expect(planSubmit([q], choose([], text)).summary).toBe(summary);
  });

  it("limits text in UTF-8 bytes", () => {
    const text = (s: string) => ({ choices: [], text: s });
    expect(draftError(banner, text("é".repeat(MAX_ANSWER_TEXT / 2)))).toBe("");
    expect(draftError(banner, text("é".repeat(MAX_ANSWER_TEXT / 2 + 1)))).toMatch(/too long/);
    expect(draftError(ttl, text("a".repeat(MAX_COMMENT)))).toBe("");
    expect(draftError(ttl, text("a".repeat(MAX_COMMENT + 1)))).toMatch(/too long/);
  });
});

describe("grouping", () => {
  it("makes one entry per item, else per session", () => {
    expect(groupEntries(allRows).map((e) => [e.key, e.rows.length])).toEqual([
      ["item:item-jules", 1],
      ["session:session-cache", 1],
      ["item:item-tmux", 1],
      ["item:item-xterm", 1],
      ["item:item-old", 3],
      ["session:session-mirror", 1],
    ]);
  });

  it("reports an answered ask's stored effects, including a refusal", () => {
    const results = storedResults({
      ...waiverRow,
      status: "answered",
      askAnswers: [
        { questionId: "ac1", choices: ["waive"], text: "", comment: "" },
        { questionId: "ac3", choices: ["not_now"], text: "", comment: "" },
      ],
      askEffects: [{ questionId: "ac1", status: "refused", reason: "the criterion changed; ask me again" }],
    });
    expect(results.map((r) => [r.label, r.detail])).toEqual([
      ["Failed", "Waive: the criterion changed; ask me again"],
      ["Not now", "Nothing changed."],
    ]);
  });
});
