import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { NeedsYouCards, type NeedsYouProps } from "../NeedsYouCards";
import { NeedsYouSplit } from "../NeedsYouSplit";
import {
  allRows,
  choicesRow,
  dispositionRow,
  legacyTextRow,
  legacyWaiverRow,
  legacyYesNoRow,
  mirroredRow,
  planRow,
  waiverRow,
} from "../fixtures";
import { choiceTestId } from "../testIds";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";

const actions = () => ({
  submitAsk: jest.fn().mockResolvedValue({ applied: true, results: [] }),
  answerLegacy: jest.fn().mockResolvedValue({ applied: true }),
});

const LAYOUTS = [
  ["cards", NeedsYouCards],
  ["split", NeedsYouSplit],
] as const;

const pressed = (key: string, value: string) => screen.getByTestId(choiceTestId(key, value)).getAttribute("aria-pressed");
const tap = (key: string, value: string) => fireEvent.click(screen.getByTestId(choiceTestId(key, value)));
const submit = () => act(async () => void fireEvent.click(screen.getByTestId("ask-submit")));
const typeInto = (key: string, value: string) => fireEvent.change(screen.getByTestId(`ask-text-${key}`), { target: { value } });

beforeEach(() => window.localStorage.clear());

describe.each(LAYOUTS)("Needs you, %s layout", (_name, Layout) => {
  const show = (requests: PlainGuidanceRequest[], props: Partial<NeedsYouProps> = {}) => {
    const a = actions();
    const view = render(<Layout requests={requests} actions={a} onAnswerMirrored={jest.fn()} {...props} />);
    return { actions: a, ...view };
  };

  it.each([
    [waiverRow, ["waive_criterion", "waive_criterion"]],
    [choicesRow, ["single", "multi", "text"]],
    [planRow, ["plan_review"]],
    [dispositionRow, ["item_disposition"]],
    [legacyYesNoRow, ["single"]],
    [legacyWaiverRow, ["single"]],
    [legacyTextRow, ["text"]],
  ])("renders every question of $id", (row, kinds) => {
    const { container } = show([row]);
    expect([...container.querySelectorAll("[data-kind]")].map((n) => n.getAttribute("data-kind"))).toEqual(kinds);
  });

  it("shows a mirrored dialog with Open session and no Submit", () => {
    const onOpenSession = jest.fn();
    show([mirroredRow], { onOpenSession });
    expect(screen.getByTestId("guidance-form-mirrored")).toBeInTheDocument();
    expect(screen.queryByTestId("ask-submit")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /open session/i }));
    expect(onOpenSession).toHaveBeenCalledWith("session-mirror");
  });

  it("never preselects or bulk-accepts a waiver", () => {
    show([waiverRow]);
    expect(pressed("ask-waivers:ac1", "waive")).toBe("false");
    expect(pressed("ask-waivers:ac3", "keep")).toBe("true");
    tap("ask-waivers:ac3", "keep");
    fireEvent.click(screen.getByTestId("ask-accept-all"));
    expect(pressed("ask-waivers:ac1", "waive")).toBe("false");
    expect(pressed("ask-waivers:ac3", "keep")).toBe("true");
  });

  it.each([
    [planRow, "ask-plan:plan", "approve"],
    [dispositionRow, "ask-stale:st", "close"],
  ])("leaves the recommended $id choice unselected", (row, key, value) => {
    show([row]);
    expect(pressed(key, value)).toBe("false");
    expect(screen.getByTestId("ask-submit")).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByTestId("ask-accept-all")).not.toBeInTheDocument();
  });

  it("submits one answer per question and reports each result", async () => {
    const a = actions();
    a.submitAsk.mockResolvedValue({
      applied: true,
      results: [{ questionId: "ac1", status: "refused", reason: "the criterion changed; ask me again" }],
    });
    render(<Layout requests={[waiverRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("ask-waivers:ac1", "waive");
    expect(screen.getByTestId("ask-plan")).toHaveTextContent("Submit will: waive 1 criterion, keep 1 criterion.");
    await submit();
    expect(a.submitAsk).toHaveBeenCalledWith("ask-waivers", [
      { questionId: "ac1", choices: ["waive"], text: "", comment: "" },
      { questionId: "ac3", choices: ["keep"], text: "", comment: "" },
    ]);
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toHaveTextContent("Failed");
    expect(screen.getByTestId("ask-result-ask-waivers:ac3")).toHaveTextContent("Answered");
    expect(screen.queryByTestId("ask-submit")).not.toBeInTheDocument();
  });

  it("warns that typed text waives nothing and sends it as a comment", async () => {
    const { actions: a } = show([waiverRow]);
    tap("ask-waivers:ac3", "keep");
    typeInto("ask-waivers:ac1", "please waive");
    expect(within(screen.getByTestId("ask-question-ask-waivers:ac1")).getByRole("status")).toHaveTextContent(/will not waive or close/);
    await submit();
    expect(a.submitAsk.mock.calls[0][1][0]).toEqual({ questionId: "ac1", choices: ["not_now"], text: "", comment: "please waive" });
  });

  it("blocks sending a plan back without saying why", async () => {
    const { actions: a } = show([planRow]);
    tap("ask-plan:plan", "revise");
    await submit();
    expect(a.submitAsk).not.toHaveBeenCalled();
    expect(screen.getByTestId("ask-plan")).toHaveTextContent(/say what to change/i);
    typeInto("ask-plan:plan", "split the task");
    await submit();
    expect(a.submitAsk).toHaveBeenCalledTimes(1);
  });

  it("submits older rows one by one through the old path, keeping unanswered ones", async () => {
    const a = actions();
    a.answerLegacy.mockResolvedValueOnce({ applied: true }).mockResolvedValueOnce({ applied: false });
    render(<Layout requests={[legacyYesNoRow, legacyWaiverRow, legacyTextRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("old-yesno:legacy", "yes");
    typeInto("old-waiver:legacy", "not yet");
    await submit();
    expect(a.answerLegacy.mock.calls).toEqual([
      ["old-yesno", "yes", false],
      ["old-waiver", "not yet", true],
    ]);
    expect(a.submitAsk).not.toHaveBeenCalled();
    expect(screen.getByTestId("ask-result-old-yesno:legacy")).toHaveTextContent("Answered");
    expect(screen.getByTestId("ask-result-old-waiver:legacy")).toHaveTextContent("Already answered");
    expect(screen.getByTestId("ask-question-old-text:legacy")).toBeInTheDocument();
  });

  it("keeps the answer and the question when sending fails", async () => {
    const a = actions();
    a.submitAsk.mockRejectedValue(new Error("offline"));
    render(<Layout requests={[planRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("ask-plan:plan", "approve");
    await submit();
    expect(screen.getByTestId("ask-result-ask-plan:plan")).toHaveTextContent("Not sent");
    expect(pressed("ask-plan:plan", "approve")).toBe("true");
    await submit();
    expect(a.submitAsk).toHaveBeenCalledTimes(2);
  });

  it("restores a draft after a reload", () => {
    const first = show([choicesRow]);
    tap("ask-choices:ttl", "5 seconds");
    typeInto("ask-choices:banner", "Old data");
    first.unmount();
    show([choicesRow]);
    expect(pressed("ask-choices:ttl", "5 seconds")).toBe("true");
    expect(screen.getByTestId("ask-text-ask-choices:banner")).toHaveValue("Old data");
  });

  it("loads no remote image and links only to http and https", () => {
    show([waiverRow]);
    const context = screen.getByTestId("ask-context");
    expect(context.querySelector("img")).toBeNull();
    expect([...context.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
      "https://github.com/example/repo/pull/2211",
      "https://example.com/run",
    ]);
  });

  it("says when nothing needs you", () => {
    show([]);
    expect(screen.getByTestId("needs-you-empty")).toBeInTheDocument();
  });
});

describe("layout behaviour", () => {
  it("opens one card at a time", () => {
    render(<NeedsYouCards requests={allRows} actions={actions()} onAnswerMirrored={jest.fn()} />);
    expect(screen.getAllByRole("button", { expanded: true })).toHaveLength(1);
    fireEvent.click(within(screen.getByTestId("needs-you-card-item:item-tmux")).getByRole("button", { expanded: false }));
    expect(screen.getAllByRole("button", { expanded: true })).toHaveLength(1);
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("moves between the list and an entry, keeping what was chosen", () => {
    render(<NeedsYouSplit requests={allRows} actions={actions()} onAnswerMirrored={jest.fn()} />);
    const split = screen.getByTestId("needs-you-split");
    expect(split).toHaveAttribute("data-detail", "false");
    fireEvent.click(screen.getByTestId("needs-you-row-item:item-tmux"));
    expect(split).toHaveAttribute("data-detail", "true");
    tap("ask-plan:plan", "approve");
    fireEvent.click(screen.getByRole("button", { name: "Next item" }));
    expect(screen.getByTestId("ask-question-ask-stale:st")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Previous item" }));
    expect(pressed("ask-plan:plan", "approve")).toBe("true");
    fireEvent.click(screen.getByTestId("needs-you-back"));
    expect(split).toHaveAttribute("data-detail", "false");
  });
});
