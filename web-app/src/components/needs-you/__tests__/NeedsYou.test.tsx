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
import type { PlainAsk, PlainGuidanceRequest } from "@/lib/api/guidanceApi";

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
    for (const link of context.querySelectorAll("a")) {
      expect(link).toHaveAttribute("target", "_blank");
      expect(link).toHaveAttribute("rel", "noopener noreferrer");
    }
    expect(context).toHaveTextContent("the run (example.com)");
  });

  it("says when nothing needs you", () => {
    show([]);
    expect(screen.getByTestId("needs-you-empty")).toBeInTheDocument();
  });

  it("retries only the rows that were not sent", async () => {
    // The ask has preselections, so a resend after its draft is forgotten would go out again.
    const a = actions();
    a.answerLegacy.mockRejectedValueOnce(new Error("offline"));
    const older = { ...legacyTextRow, itemId: undefined, sessionUuid: "session-cache" };
    render(<Layout requests={[choicesRow, older]} actions={a} onAnswerMirrored={jest.fn()} />);
    typeInto("old-text:legacy", "flag_x");
    await submit();
    await submit();
    expect(a.submitAsk).toHaveBeenCalledTimes(1);
    expect(a.answerLegacy).toHaveBeenCalledTimes(2);
  });

  it("keeps results after the source drops the answered row", async () => {
    const a = actions();
    a.submitAsk.mockResolvedValue({ applied: true, results: [{ questionId: "ac1", status: "refused", reason: "ask me again" }] });
    const props = { actions: a, onAnswerMirrored: jest.fn() };
    const { rerender } = render(<Layout requests={[waiverRow]} {...props} />);
    tap("ask-waivers:ac1", "waive");
    await submit();
    rerender(<Layout requests={[]} {...props} />);
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toHaveTextContent("ask me again");
    expect(screen.queryByTestId("ask-submit")).not.toBeInTheDocument();
    expect(screen.queryByTestId("ask-question-ask-waivers:ac1")).not.toBeInTheDocument();
  });

  it("lets a text-only ask be declined, and typing clears Not now", async () => {
    const ask = choicesRow.ask as PlainAsk;
    const { actions: a } = show([{ ...choicesRow, ask: { ...ask, questions: [ask.questions[2]] } }]);
    tap("ask-choices:banner", "not_now");
    typeInto("ask-choices:banner", "Old");
    expect(pressed("ask-choices:banner", "not_now")).toBe("false");
    tap("ask-choices:banner", "not_now");
    expect(screen.getByTestId("ask-text-ask-choices:banner")).toHaveValue("");
    await submit();
    expect(a.submitAsk).toHaveBeenCalledWith("ask-choices", [{ questionId: "banner", choices: ["not_now"], text: "", comment: "" }]);
  });

  it("announces results in a region that is there before the first one", async () => {
    const { container } = show([planRow]);
    const live = container.querySelector('[role="status"]') as HTMLElement;
    expect(live).toBeEmptyDOMElement();
    tap("ask-plan:plan", "approve");
    await submit();
    expect(within(live).getByTestId("ask-result-ask-plan:plan")).toBeInTheDocument();
  });

  it("accepts recommendations without replacing a choice or a comment", () => {
    show([choicesRow]);
    tap("ask-choices:ttl", "30 seconds");
    tap("ask-choices:ttl", "5 seconds");
    tap("ask-choices:followups", "Flaky test");
    tap("ask-choices:followups", "Leaked goroutine");
    typeInto("ask-choices:followups", "later");
    fireEvent.click(screen.getByTestId("ask-accept-all"));
    expect(pressed("ask-choices:ttl", "5 seconds")).toBe("true");
    expect(pressed("ask-choices:followups", "Flaky test")).toBe("true");
    expect(screen.getByTestId("ask-text-ask-choices:followups")).toHaveValue("later");
  });

  it("adds a second choice to a multi question", async () => {
    const { actions: a } = show([choicesRow]);
    tap("ask-choices:followups", "Rename");
    await submit();
    expect(a.submitAsk.mock.calls[0][1][1].choices).toEqual(["Flaky test", "Leaked goroutine", "Rename"]);
  });

  it("sends once while busy and locks the answers", async () => {
    const a = actions();
    let finish: (v: unknown) => void = () => {};
    a.submitAsk.mockReturnValue(new Promise((resolve) => (finish = resolve)));
    render(<Layout requests={[choicesRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    await submit();
    await submit();
    expect(a.submitAsk).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("ask-submit")).toHaveTextContent("Sending…");
    expect(screen.getByTestId("ask-accept-all")).toBeDisabled();
    tap("ask-choices:ttl", "5 seconds");
    expect(pressed("ask-choices:ttl", "5 seconds")).toBe("false");
    await act(async () => finish({ applied: true, results: [] }));
  });

  it("shows what is stored when a batch was already answered", async () => {
    const a = actions();
    a.submitAsk.mockResolvedValue({
      applied: false,
      results: [],
      request: { ...planRow, status: "answered", askAnswers: [{ questionId: "plan", choices: ["revise"], text: "", comment: "no" }] },
    });
    render(<Layout requests={[planRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("ask-plan:plan", "approve");
    await submit();
    const result = screen.getByTestId("ask-result-ask-plan:plan");
    expect(result).toHaveTextContent("Already answered");
    expect(result).toHaveTextContent("Send back");
  });

  it.each([
    ["pending", "Pending"],
    ["applied", "Applied"],
  ])("labels a %s effect", async (status, label) => {
    const a = actions();
    a.submitAsk.mockResolvedValue({ applied: true, results: [{ questionId: "plan", status, reason: "" }] });
    render(<Layout requests={[planRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("ask-plan:plan", "approve");
    await submit();
    expect(screen.getByTestId("ask-result-ask-plan:plan")).toHaveTextContent(label);
  });

  it("reports why an older answer was not applied", async () => {
    const a = actions();
    a.answerLegacy.mockResolvedValue({ applied: true, notAppliedReason: "the criterion changed" });
    render(<Layout requests={[legacyYesNoRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("old-yesno:legacy", "no");
    await submit();
    expect(screen.getByTestId("ask-result-old-yesno:legacy")).toHaveTextContent("Not appliedShould the retry be automatic?the criterion changed");
  });

  it("warns that typed text on an older waiver request waives nothing", () => {
    show([{ ...legacyWaiverRow, askerSessionUuid: "asker" }]);
    typeInto("old-waiver:legacy", "go ahead");
    expect(within(screen.getByTestId("ask-question-old-waiver:legacy")).getByRole("status")).toHaveTextContent(/will not waive or close/);
  });

  it("warns up front when nothing will read a waiver's typed text", () => {
    show([legacyWaiverRow]);
    expect(within(screen.getByTestId("ask-question-old-waiver:legacy")).getByRole("status")).toHaveTextContent(/No agent is waiting/);
  });

  it.each([
    ["answered", "Already answered"],
    ["cancelled", "Cancelled"],
  ])("keeps the draft when the row turns out to be %s", async (status, label) => {
    const a = actions();
    a.answerLegacy.mockResolvedValue({ applied: false, request: { ...legacyTextRow, status } });
    render(<Layout requests={[legacyTextRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    typeInto("old-text:legacy", "flag_x");
    await submit();
    expect(screen.getByTestId("ask-result-old-text:legacy")).toHaveTextContent(label);
    expect(window.localStorage.getItem("ssq:ask-draft:old-text")).toContain("flag_x");
  });

  it("does not preselect or send a row that joins an entry later", async () => {
    const a = actions();
    const props = { actions: a, onAnswerMirrored: jest.fn() };
    const older = { ...legacyTextRow, itemId: "item-jules" };
    const { rerender } = render(<Layout requests={[older]} {...props} />);
    rerender(<Layout requests={[older, waiverRow]} {...props} />);
    expect(pressed("ask-waivers:ac3", "keep")).toBe("false");
    typeInto("old-text:legacy", "flag_x");
    await submit();
    expect(a.submitAsk).not.toHaveBeenCalled();
  });

  it("sends an older text answer on Ctrl+Enter", async () => {
    const { actions: a } = show([legacyTextRow]);
    typeInto("old-text:legacy", "flag_x");
    await act(async () => void fireEvent.keyDown(screen.getByTestId("ask-text-old-text:legacy"), { key: "Enter", ctrlKey: true }));
    expect(a.answerLegacy).toHaveBeenCalledWith("old-text", "flag_x", true);
  });

  it("links to the backlog item", () => {
    show([planRow]);
    expect(screen.getByRole("link", { name: "Open backlog item" })).toHaveAttribute("href", "/backlog?item=item-tmux");
  });

  it("calls a lost response unconfirmed once the question closes, and prefers what the server stored", async () => {
    const a = actions();
    a.submitAsk.mockRejectedValue(new Error("offline"));
    const props = { actions: a, onAnswerMirrored: jest.fn() };
    const { rerender } = render(<Layout requests={[planRow]} {...props} />);
    tap("ask-plan:plan", "approve");
    await submit();
    rerender(<Layout requests={[]} {...props} />);
    expect(screen.getByTestId("ask-result-ask-plan:plan")).toHaveTextContent("Unconfirmed");
    expect(screen.queryByText("Answered")).not.toBeInTheDocument();
    const askAnswers = [{ questionId: "plan", choices: ["approve"], text: "", comment: "" }];
    rerender(<Layout requests={[{ ...planRow, status: "answered", askAnswers }]} {...props} />);
    expect(screen.getByTestId("ask-result-ask-plan:plan")).toHaveTextContent("Answered");
  });

  it("says nothing needs you once everything is answered, keeping the results", async () => {
    show([planRow]);
    expect(screen.queryByTestId("needs-you-empty")).not.toBeInTheDocument();
    tap("ask-plan:plan", "approve");
    await submit();
    expect(screen.getByTestId("needs-you-empty")).toBeInTheDocument();
    expect(screen.getByTestId("ask-result-ask-plan:plan")).toBeInTheDocument();
  });

  it("opens each mirrored row's own session and keeps it once answered", () => {
    const onOpenSession = jest.fn();
    const older = { ...legacyTextRow, itemId: "item-jules", sessionUuid: "other-session" };
    const mirroredOwn = { ...mirroredRow, itemId: "item-jules" };
    const { rerender, actions: a } = show([older, mirroredOwn], { onOpenSession });
    fireEvent.click(screen.getByRole("button", { name: /open session/i }));
    expect(onOpenSession).toHaveBeenCalledWith("session-mirror");
    rerender(<Layout requests={[older, { ...mirroredOwn, status: "answered" }]} actions={a} onAnswerMirrored={jest.fn()} />);
    expect(screen.getByTestId("guidance-request-mirrored")).toHaveTextContent("Answered");
  });

  it("drops a draft on success and keeps it on failure", async () => {
    const a = actions();
    a.submitAsk.mockRejectedValueOnce(new Error("offline"));
    render(<Layout requests={[planRow]} actions={a} onAnswerMirrored={jest.fn()} />);
    tap("ask-plan:plan", "approve");
    await submit();
    expect(window.localStorage.getItem("ssq:ask-draft:ask-plan")).toContain("approve");
    await submit();
    expect(window.localStorage.getItem("ssq:ask-draft:ask-plan")).toBeNull();
  });

  it.each([
    ["not JSON", "{"],
    ["null", "null"],
    ["a malformed draft", JSON.stringify({ ttl: { choices: "5 seconds" } })],
    ["a choice no longer offered", JSON.stringify({ ttl: { choices: ["1 hour"], text: "" } })],
  ])("falls back to the preselection when storage holds %s", (_case, stored) => {
    window.localStorage.setItem("ssq:ask-draft:ask-choices", stored);
    show([choicesRow]);
    expect(pressed("ask-choices:ttl", "30 seconds")).toBe("true");
  });

  it("shows each ask's context with its own questions, and older rows alongside", () => {
    const second = { ...planRow, itemId: "item-jules", ask: { ...(planRow.ask as PlainAsk), context: { markdown: "The plan", diff: "", links: [] } } };
    show([waiverRow, second, { ...legacyTextRow, itemId: "item-jules" }]);
    const order = [
      ...screen.getByTestId(/needs-you-(card-item:item-jules|split)/).querySelectorAll('[data-testid="ask-context"], [data-kind]'),
    ].map((n) => n.getAttribute("data-kind") ?? (n.textContent?.includes("The plan") ? "plan context" : "waiver context"));
    expect(order).toEqual(["waiver context", "waive_criterion", "waive_criterion", "plan context", "plan_review", "text"]);
  });

  it("locks a mirrored row while it sends, shows its error and lets it be retried", () => {
    const onAnswerMirrored = jest.fn();
    const dismissError = jest.fn();
    const request = { ...mirroredRow, source: "agent_mcp" };
    const view = (busy: boolean, message?: string) => (
      <Layout
        requests={[request]}
        actions={actions()}
        onAnswerMirrored={onAnswerMirrored}
        mirroredSends={{
          busyIds: new Set(busy ? ["mirrored"] : []),
          errors: message ? { mirrored: { question: "Which database?", message } } : {},
          dismissError,
        }}
      />
    );
    const choose = () => fireEvent.click(screen.getByRole("button", { name: "SQLite" }));
    const { rerender } = render(view(false));
    choose();
    rerender(view(true));
    choose();
    expect(onAnswerMirrored).toHaveBeenCalledTimes(1);
    rerender(view(false, "offline"));
    expect(screen.getByRole("alert")).toHaveTextContent("offline");
    choose();
    expect(onAnswerMirrored).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByTestId("guidance-answer-error-dismiss-mirrored"));
    expect(dismissError).toHaveBeenCalledWith("mirrored");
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

  it.each(LAYOUTS)("keeps the open entry when a refetch puts another first (%s)", (_name, Layout) => {
    const props = { actions: actions(), onAnswerMirrored: jest.fn() };
    const { rerender } = render(<Layout requests={[planRow]} {...props} />);
    rerender(<Layout requests={[dispositionRow, planRow]} {...props} />);
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
    expect(screen.queryByTestId("ask-question-ask-stale:st")).not.toBeInTheDocument();
  });

  it("moves focus to the opened entry and back to its row", () => {
    render(<NeedsYouSplit requests={[planRow, dispositionRow]} actions={actions()} onAnswerMirrored={jest.fn()} />);
    fireEvent.click(screen.getByTestId("needs-you-row-item:item-tmux"));
    expect(screen.getByRole("heading", { level: 3 })).toHaveFocus();
    fireEvent.click(screen.getByTestId("needs-you-back"));
    expect(screen.getByTestId("needs-you-row-item:item-tmux")).toHaveFocus();
  });

  it("returns to the list when the open entry is removed", () => {
    const props = { actions: actions(), onAnswerMirrored: jest.fn() };
    const { rerender } = render(<NeedsYouSplit requests={[planRow, dispositionRow]} {...props} />);
    fireEvent.click(screen.getByTestId("needs-you-row-item:item-tmux"));
    rerender(<NeedsYouSplit requests={[dispositionRow]} {...props} />);
    expect(screen.getByTestId("needs-you-split")).toHaveAttribute("data-detail", "false");
    expect(screen.getByTestId("ask-question-ask-stale:st")).toBeInTheDocument();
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
