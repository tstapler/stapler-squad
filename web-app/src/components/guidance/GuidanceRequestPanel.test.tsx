import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { GuidanceRequestPanel } from "./GuidanceRequestPanel";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";

let mockRequests: PlainGuidanceRequest[] = [];
let mockApplied = true;
const mockAnswer = jest.fn().mockImplementation(() => {
  const promise = Promise.resolve({ data: { applied: mockApplied } });
  return Object.assign(promise, { unwrap: () => promise.then((r) => r.data) });
});

jest.mock("@/lib/api/guidanceApi", () => ({
  useListGuidanceRequestsQuery: () => ({
    data: { requests: mockRequests, pendingCount: mockRequests.filter((r) => r.status === "pending").length, cap: 4 },
    isLoading: false,
    error: null,
  }),
  useAnswerGuidanceRequestMutation: () => [mockAnswer, {}],
}));

function row(overrides: Partial<PlainGuidanceRequest>): PlainGuidanceRequest {
  return {
    id: "gr-1",
    scope: "backlog-item",
    itemId: "item-1",
    sessionUuid: "",
    questionText: "Should we proceed?",
    questionType: "yes-no",
    options: [],
    answer: "",
    status: "pending",
    createdAt: undefined,
    answeredAt: undefined,
    ...overrides,
  };
}

beforeEach(() => {
  jest.clearAllMocks();
  mockRequests = [];
  mockApplied = true;
});

describe("GuidanceRequestPanel", () => {
  it("labels a pending request_owner_action request 'Waiting for your decision' and strips the marker", () => {
    mockRequests = [row({ questionText: "[Owner action] macOS proof waived?", questionType: "multiple-choice", options: ["record waiver"] })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
    expect(screen.getByTestId("guidance-request-status")).toHaveTextContent("Waiting for your decision");
    expect(screen.getByText("macOS proof waived?")).toBeInTheDocument();
    expect(screen.queryByText(/\[Owner action\]/)).not.toBeInTheDocument();
  });

  it("drops the 'Waiting for your decision' badge once the owner request is answered", () => {
    const pending = row({ questionText: "[Owner action] macOS proof waived?", questionType: "multiple-choice", options: ["record waiver"] });
    mockRequests = [pending];
    const { rerender } = render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
    expect(screen.getByText("Waiting for your decision")).toBeInTheDocument();
    mockRequests = [{ ...pending, status: "answered", answer: "record waiver" }];
    rerender(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
    expect(screen.queryByText("Waiting for your decision")).not.toBeInTheDocument();
    expect(screen.getByTestId("guidance-request-status")).toHaveTextContent("Answered");
  });

  it("keeps the plain 'Pending' label for an ordinary guidance request", () => {
    mockRequests = [row({})];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
    expect(screen.getByTestId("guidance-request-status")).toHaveTextContent("Pending");
  });

  it("renders nothing when there are no requests for the scope", () => {
    const { container } = render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("renders a pending yes/no question and submits an answer", async () => {
    mockRequests = [row({ id: "gr-yn" })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    expect(screen.getByTestId("guidance-request-gr-yn")).toBeInTheDocument();
    expect(screen.getByText("Should we proceed?")).toBeInTheDocument();
    expect(screen.getByTestId("guidance-request-status")).toHaveTextContent("Pending");

    fireEvent.click(screen.getByTestId("guidance-answer-yes-gr-yn"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "gr-yn", answer: "yes" }));
  });

  it("renders multiple-choice options and submits the chosen one", async () => {
    mockRequests = [row({ id: "gr-mc", questionType: "multiple-choice", options: ["A", "B", "C"] })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    fireEvent.click(screen.getByTestId("guidance-answer-option-gr-mc-A"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "gr-mc", answer: "A" }));
  });

  it("renders a short-answer form and submits typed text", async () => {
    mockRequests = [row({ id: "gr-sa", questionType: "short-answer" })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    fireEvent.change(screen.getByTestId("guidance-answer-input-gr-sa"), { target: { value: "use option B" } });
    fireEvent.click(screen.getByTestId("guidance-answer-submit-gr-sa"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "gr-sa", answer: "use option B", freeForm: true }));
  });

  it("lets a yes-no question be answered with typed free-form text", async () => {
    mockRequests = [row({ id: "gr-free" })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    fireEvent.change(screen.getByTestId("guidance-answer-input-gr-free"), { target: { value: "yes, but only for kibitzer" } });
    fireEvent.click(screen.getByTestId("guidance-answer-submit-gr-free"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "gr-free", answer: "yes, but only for kibitzer", freeForm: true }));
  });

  it("shows an already-answered message when the answer lost the race (applied=false)", async () => {
    mockApplied = false;
    mockRequests = [row({ id: "gr-race" })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    fireEvent.click(screen.getByTestId("guidance-answer-yes-gr-race"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "gr-race", answer: "yes" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("This question was already answered by someone else.");
  });

  it("shows why a stored answer was not applied", async () => {
    mockRequests = [row({ id: "gr-na", questionType: "yes-no" })];
    mockAnswer.mockImplementationOnce(() => {
      const promise = Promise.resolve({ data: { applied: true, notAppliedReason: "criterion 1: already done" } });
      return Object.assign(promise, { unwrap: () => promise.then((r) => r.data) });
    });
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    fireEvent.click(screen.getByTestId("guidance-answer-yes-gr-na"));

    expect(await screen.findByRole("alert")).toHaveTextContent("Not applied: criterion 1: already done");
  });

  it("shows the answer and no form for an answered question", () => {
    mockRequests = [row({ id: "gr-done", status: "answered", answer: "yes" })];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    expect(screen.getByTestId("guidance-request-status")).toHaveTextContent("Answered");
    expect(screen.getByText("Answer: yes")).toBeInTheDocument();
    expect(screen.queryByTestId("guidance-answer-yes-gr-done")).not.toBeInTheDocument();
  });

  describe("expand/collapse of long text", () => {
    const long = (c: string) => c.repeat(301);

    it("shows a toggle for long question text and flips aria-expanded on click", () => {
      mockRequests = [row({ questionText: long("q") })];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      const toggle = screen.getByTestId("guidance-question-toggle");
      expect(toggle).toHaveTextContent("Show more");
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(toggle).toHaveAttribute("aria-label", "Show more question text");
      expect(screen.getByTestId("guidance-question-text")).toHaveAttribute("data-expanded", "false");
      fireEvent.click(toggle);
      expect(screen.getByTestId("guidance-question-text")).toHaveAttribute("data-expanded", "true");
      expect(toggle).toHaveTextContent("Show less");
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      fireEvent.click(toggle);
      expect(toggle).toHaveAttribute("aria-expanded", "false");
    });

    it("renders no toggle for short question text", () => {
      mockRequests = [row({ questionText: "q".repeat(300) })];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      expect(screen.queryByTestId("guidance-question-toggle")).not.toBeInTheDocument();
    });

    it("expands a long answer independently of the question", () => {
      mockRequests = [row({ status: "answered", questionText: long("q"), answer: long("a") })];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      fireEvent.click(screen.getByTestId("guidance-answer-toggle"));
      expect(screen.getByTestId("guidance-answer-toggle")).toHaveAttribute("aria-expanded", "true");
      expect(screen.getByTestId("guidance-question-toggle")).toHaveAttribute("aria-expanded", "false");
    });

    it("renders no toggle for a short answer", () => {
      mockRequests = [row({ status: "answered", answer: "a".repeat(300) })];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      expect(screen.queryByTestId("guidance-answer-toggle")).not.toBeInTheDocument();
    });

    it("keeps expand state per item", () => {
      mockRequests = [row({ id: "a", questionText: long("x") }), row({ id: "b", questionText: long("y") })];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      const [first, second] = screen.getAllByTestId("guidance-question-toggle");
      fireEvent.click(first);
      expect(first).toHaveAttribute("aria-expanded", "true");
      expect(second).toHaveAttribute("aria-expanded", "false");
    });

    it("clamps long question text on an answered structured request", () => {
      mockRequests = [
        row({
          status: "answered",
          answer: "ok",
          questionText: "s".repeat(301),
          questions: [{ question: "Pick", header: "", multiSelect: false, options: [{ label: "A", description: "" }] }],
        } as Partial<PlainGuidanceRequest>),
      ];
      render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);
      const toggle = screen.getByTestId("guidance-question-toggle");
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      fireEvent.click(toggle);
      expect(toggle).toHaveAttribute("aria-expanded", "true");
    });
  });
});

describe("GuidanceRequestPanel hook-mirrored questions", () => {
  const hookRow = () =>
    row({
      id: "gr-hook",
      scope: "session",
      sessionUuid: "s-1",
      itemId: "",
      source: "ask_user_question_hook",
      deliveryRoute: "live_keystroke",
      questions: [{ question: "Which color?", header: "Color", multiSelect: false, options: [{ label: "Red", description: "" }] }],
    });

  it("offers only Open session: the panel cannot type into the pane", () => {
    mockRequests = [hookRow()];
    const onOpenSession = jest.fn();
    render(<GuidanceRequestPanel scope="session" scopeKey="s-1" onOpenSession={onOpenSession} />);

    expect(screen.getByText("Which color?")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Red" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("guidance-other")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Open session" }));
    expect(onOpenSession).toHaveBeenCalledTimes(1);
    expect(mockAnswer).not.toHaveBeenCalled();
  });

  it.each([
    ["partly typed", { deliveryState: "aborted_partial" }],
    ["not delivered", { deliveryState: "delivery_failed" }],
    ["archived", { sessionArchived: true }],
  ])("shows no retry, dismiss or save promise when the row is %s", (_name, extra) => {
    mockRequests = [{ ...hookRow(), ...extra }];
    render(<GuidanceRequestPanel scope="session" scopeKey="s-1" onOpenSession={jest.fn()} />);

    expect(screen.getAllByRole("button", { name: "Open session" })).toHaveLength(1);
    expect(screen.queryByRole("button", { name: /retry|dismiss/i })).not.toBeInTheDocument();
    expect(screen.queryByText(/will be saved/i)).not.toBeInTheDocument();
  });

  it("keeps a pending structured question from any other source answerable", () => {
    mockRequests = [{ ...hookRow(), source: "agent_mcp" }];
    render(<GuidanceRequestPanel scope="session" scopeKey="s-1" onOpenSession={jest.fn()} />);

    expect(screen.getByRole("button", { name: "Red" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Open session" })).not.toBeInTheDocument();
  });

  it("offers Open session instead of dead buttons on an answered row still showing", () => {
    mockRequests = [{ ...hookRow(), status: "answered", answer: "Red", deliveryState: "delivery_failed" }];
    const onOpenSession = jest.fn();
    render(<GuidanceRequestPanel scope="session" scopeKey="s-1" onOpenSession={onOpenSession} />);

    expect(screen.queryByRole("button", { name: /retry|handled|dismiss/i })).not.toBeInTheDocument();
    expect(screen.queryByText(/before retrying/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Open session" }));
    expect(onOpenSession).toHaveBeenCalledTimes(1);
  });
});

describe("GuidanceRequestPanel batched asks", () => {
  const ask = row({
    id: "gr-ask",
    questionText: "Release plan",
    questionType: "short-answer",
    askVersion: 1,
    ask: {
      title: "Release plan",
      questions: [{ id: "a", kind: "text", prompt: "Which database?", why: "", evidence: "", recommended: [], choices: [] }],
    },
  });

  it("lists the prompts with a Review Queue link and no input", () => {
    mockRequests = [ask];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    expect(screen.getByText("Which database?")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Answer in Review Queue" })).toHaveAttribute("href", "/review-queue?ask=gr-ask");
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("shows the server's summary and no link once answered", () => {
    mockRequests = [{ ...ask, status: "answered", answer: "Release plan: sqlite" }];
    render(<GuidanceRequestPanel scope="backlog-item" scopeKey="item-1" />);

    expect(screen.getByTestId("guidance-answer-text")).toHaveTextContent("Release plan: sqlite");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });
});
