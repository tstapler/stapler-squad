/** `ask_owner` stage:ui on the page: "Needs you" in both layouts, submission with per-answer results, `?ask=`. */
import React from "react";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { legacyWaiverRow, legacyYesNoRow, mirroredRow, planRow, waiverRow } from "@/components/needs-you/fixtures";
import { createMemoryNav, type MemoryNavStore } from "@/lib/nav/impl.memory";
import { choiceTestId } from "@/components/needs-you/testIds";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { routes } from "@/lib/routes";

let mockDensity: "dense" | "legacy" = "legacy";
let mockFlagOn = true;
let mockRows: PlainGuidanceRequest[] | undefined = [];
let mockError: unknown;
let mockNav: MemoryNavStore;
let mockBacklog: { id: string; title: string }[] = [];

const resolved = (value: unknown) => ({ unwrap: () => Promise.resolve(value) });
const mockSubmitAsk = jest.fn();
const mockAnswer = jest.fn();

jest.mock("@/lib/hooks/useFeatureFlagValue", () => ({
  useFeatureFlagValue: (name: string, scope?: string) => name === "ask_owner" && scope === "stage:ui" && mockFlagOn,
}));
jest.mock("@/lib/api/guidanceApi", () => ({
  useListAllPendingGuidanceRequestsQuery: () => ({ data: mockRows, isLoading: mockRows === undefined && !mockError, error: mockError }),
  useAnswerGuidanceRequestMutation: () => [mockAnswer, {}],
  useSubmitAskMutation: () => [mockSubmitAsk, {}],
}));
jest.mock("@/lib/features/reviewQueueFlags", () => ({
  useReviewQueueFlags: () => ({ density: mockDensity, prefetchCap: 0 }),
}));
jest.mock("@/lib/nav", () => {
  const { useMemo, useSyncExternalStore } = jest.requireActual("react");
  return {
    ...jest.requireActual("@/lib/nav/impl.memory"),
    useSearchParams: () => {
      const location = useSyncExternalStore(mockNav.subscribe, mockNav.getLocation);
      return useMemo(() => new URLSearchParams(location.split("?")[1] ?? ""), [location]);
    },
    useRouter: () => mockNav.router,
  };
});
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: jest.fn() }));
jest.mock("@/lib/hooks/useFocusTrap", () => ({ useFocusTrap: jest.fn() }));
jest.mock("@/lib/hooks/useKeyboard", () => ({ useKeyboard: jest.fn() }));
jest.mock("@/lib/hooks/useWatchBacklogItems", () => ({ useWatchBacklogItems: () => ({ items: mockBacklog, connectionState: "live" }) }));
jest.mock("@/lib/backlog/itemActions", () => ({ getAvailableActions: () => ({ actions: new Set(["approve_plan"]) }) }));
const mockIndex = { index: new Map() };
jest.mock("@/lib/hooks/useBacklogService", () => ({ useBacklogSessionIndex: () => mockIndex }));
jest.mock("@/components/sessions/ReviewQueuePanel", () => ({
  ReviewQueuePanel: (p: { denseChrome?: { lanes: React.ReactNode } }) => <>{p.denseChrome?.lanes}</>,
}));
jest.mock("@/components/sessions/SessionDetail", () => ({ SessionDetail: () => null }));
const mockQueue = { items: [], loading: false, error: null, lastUpdatedAt: Date.now(), acknowledgeSession: jest.fn() };
const mockSessions = { sessions: [] };
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: () => mockQueue }));
jest.mock("@/lib/contexts/SessionServiceContext", () => ({ useSessionServiceContext: () => mockSessions }));

import ReviewQueuePage from "../page";

const tap = (key: string, value: string) => fireEvent.click(screen.getByTestId(choiceTestId(key, value)));
const submit = () => act(async () => void fireEvent.click(screen.getByTestId("ask-submit")));

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  mockDensity = "legacy";
  mockFlagOn = true;
  startAt("/review-queue");
  mockBacklog = [];
  mockError = undefined;
  mockRows = [waiverRow, legacyYesNoRow];
  mockSubmitAsk.mockReturnValue(
    resolved({ applied: true, results: [{ questionId: "ac1", status: "refused", reason: "The criterion changed, ask me again." }] })
  );
  mockAnswer.mockReturnValue(resolved({ applied: true }));
});

function startAt(url: string) {
  mockNav = createMemoryNav([url]);
  jest.spyOn(mockNav.router, "push");
}
const goTo = (url: string) => act(() => mockNav.router.push(url));
const rejected = (error: string) => ({ unwrap: () => Promise.reject({ status: -1, error }) });

const openNeedsYou = () => {
  if (mockDensity === "dense") fireEvent.click(screen.getByTestId("lane-chip-needs-you"));
};
const openEntry = (key: string) =>
  fireEvent.click(
    mockDensity === "dense"
      ? screen.getByTestId(`needs-you-row-${key}`)
      : within(screen.getByTestId(`needs-you-card-${key}`)).getAllByRole("button")[0]
  );

describe.each(["legacy", "dense"] as const)("Needs you on the Review Queue, %s layout", (density) => {
  beforeEach(() => {
    mockDensity = density;
  });

  it("shows new and old rows and submits each through its own path, with per-answer results", async () => {
    render(<ReviewQueuePage />);
    openNeedsYou();
    expect(screen.queryByTestId("owner-action-section")).not.toBeInTheDocument();

    tap("ask-waivers:ac1", "waive");
    await submit();
    expect(mockSubmitAsk).toHaveBeenCalledWith({
      id: "ask-waivers",
      answers: [
        { questionId: "ac1", choices: ["waive"], text: "", comment: "" },
        { questionId: "ac3", choices: ["keep"], text: "", comment: "" },
      ],
    });
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toHaveTextContent("The criterion changed, ask me again.");
    expect(screen.getByTestId("ask-result-ask-waivers:ac3")).toHaveTextContent("Keep");

    openEntry("item:item-old");
    tap("old-yesno:legacy", "yes");
    await submit();
    expect(mockAnswer).toHaveBeenCalledWith({ id: "old-yesno", answer: "yes", freeForm: false });
    expect(screen.getByTestId("ask-result-old-yesno:legacy")).toHaveTextContent("Answered");
  });

  it("keeps the draft and says so when the send fails", async () => {
    mockSubmitAsk.mockReturnValue({ unwrap: () => Promise.reject({ status: -1, error: "sign in to waive" }) });
    render(<ReviewQueuePage />);
    openNeedsYou();
    tap("ask-waivers:ac1", "waive");
    await submit();
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toHaveTextContent("sign in to waive");
    expect(screen.getByTestId(choiceTestId("ask-waivers:ac1", "waive"))).toHaveAttribute("aria-pressed", "true");
  });

  it("opens the entry a ?ask= link names", () => {
    startAt("/review-queue?ask=ask-plan");
    mockRows = [waiverRow, planRow];
    render(<ReviewQueuePage />);
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("lists a plan asked through ask_owner once", () => {
    mockRows = [planRow];
    mockBacklog = [{ id: "item-tmux", title: "Asked" }, { id: "other", title: "Not asked" }];
    render(<ReviewQueuePage />);
    if (density === "dense") fireEvent.click(screen.getByTestId("lane-chip-plans"));
    expect(screen.getByTestId("plan-review-item-other")).toBeInTheDocument();
    expect(screen.queryByTestId("plan-review-item-item-tmux")).not.toBeInTheDocument();
  });

  it("is unchanged with the flag off", () => {
    mockFlagOn = false;
    startAt("/review-queue?ask=ask-waivers");
    mockRows = [waiverRow, legacyWaiverRow]; // the second is an owner-action request, which the old list shows
    render(<ReviewQueuePage />);
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
    expect(screen.queryByTestId("lane-chip-needs-you")).not.toBeInTheDocument();
    expect(screen.getByTestId(density === "dense" ? "lane-chip-questions" : "owner-action-section")).toBeInTheDocument();
  });

  it("drops ?ask= once used, keeping the linked entry open", () => {
    startAt("/review-queue?ask=ask-plan");
    mockRows = [waiverRow, planRow];
    render(<ReviewQueuePage />);
    expect(mockNav.getLocation()).toBe("/review-queue");
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("opens a deep link whose rows load after the first render", () => {
    startAt("/review-queue?ask=ask-plan");
    mockRows = undefined;
    const { rerender } = render(<ReviewQueuePage />);
    expect(screen.queryByTestId("needs-you-empty")).not.toBeInTheDocument();
    mockRows = [waiverRow, planRow];
    rerender(<ReviewQueuePage />);
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("follows a link that arrives after mount, and follows it again", () => {
    mockRows = [waiverRow, planRow];
    render(<ReviewQueuePage />);
    goTo("/review-queue?ask=ask-plan");
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();

    if (density === "dense") fireEvent.click(screen.getByTestId("needs-you-close"));
    else openEntry("item:item-jules");
    expect(screen.queryByTestId("ask-question-ask-plan:plan")).not.toBeInTheDocument();

    goTo("/review-queue?ask=ask-plan");
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("sends a mirrored row through its own button and reports a failure", async () => {
    mockRows = [{ ...mirroredRow, source: "agent_mcp" }];
    mockAnswer.mockReturnValueOnce(rejected("offline"));
    render(<ReviewQueuePage />);
    openNeedsYou();
    const choose = () => act(async () => void fireEvent.click(screen.getByRole("button", { name: "SQLite" })));

    await choose();
    expect(screen.getByTestId("guidance-answer-error-dismiss-mirrored").closest('[role="alert"]')).toHaveTextContent("Failed to submit answer");
    await choose();
    expect(mockAnswer).toHaveBeenLastCalledWith(expect.objectContaining({ id: "mirrored", answer: "SQLite" }));
    expect(mockAnswer).toHaveBeenCalledTimes(2);
    expect(screen.queryByTestId("guidance-answer-error-dismiss-mirrored")).not.toBeInTheDocument();
  });

  it("keeps the results once the answered rows are gone", async () => {
    mockRows = [waiverRow];
    const { rerender } = render(<ReviewQueuePage />);
    openNeedsYou();
    await submit();
    mockRows = [];
    rerender(<ReviewQueuePage />);
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toBeInTheDocument();
  });

  it("says a failed first load failed, not that nothing is waiting", () => {
    mockRows = undefined;
    mockError = { status: -1, error: "offline" };
    startAt("/review-queue?ask=ask-plan");
    render(<ReviewQueuePage />);
    expect(screen.getAllByText("Could not load requests.")).toHaveLength(density === "dense" ? 2 : 1);
    expect(screen.queryByTestId("needs-you-empty")).not.toBeInTheDocument();
  });

  it("does not report a load failure while earlier rows are still shown", () => {
    mockError = { status: -1, error: "offline" };
    render(<ReviewQueuePage />);
    openNeedsYou();
    expect(screen.queryByText("Could not load requests.")).not.toBeInTheDocument();
  });

  it("does not let a waiver ask hide the same item's plan review", () => {
    mockRows = [waiverRow];
    mockBacklog = [{ id: "item-jules", title: "Plan pending" }];
    render(<ReviewQueuePage />);
    if (density === "dense") fireEvent.click(screen.getByTestId("lane-chip-plans"));
    expect(screen.getByTestId("plan-review-item-item-jules")).toBeInTheDocument();
  });
});

it("scrolls the linked card into view in the legacy layout", () => {
  const scroll = jest.fn();
  Element.prototype.scrollIntoView = scroll;
  startAt("/review-queue?ask=ask-plan");
  mockRows = [waiverRow, planRow];
  render(<ReviewQueuePage />);
  expect(scroll.mock.contexts).toEqual([screen.getByTestId("needs-you-card-item:item-tmux")]);
});

describe("Needs you overlay, dense layout", () => {
  beforeEach(() => {
    mockDensity = "dense";
  });

  const close = () => fireEvent.click(screen.getByTestId("needs-you-close"));

  it("closes, and stays closed after a linked session detail is left", () => {
    startAt("/review-queue?ask=ask-waivers");
    render(<ReviewQueuePage />);
    close();
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
    goTo("/review-queue?session=s1");
    act(() => mockNav.router.back());
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
  });

  it("closes before opening the row's session", () => {
    mockRows = [mirroredRow];
    render(<ReviewQueuePage />);
    openNeedsYou();
    fireEvent.click(screen.getByRole("button", { name: "Open session" }));
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
    expect(mockNav.router.push).toHaveBeenCalledWith(routes.sessionDetail("session-mirror"));
  });

  it("keeps a send in flight across close: no double send, and its result is there on reopen", async () => {
    let finish: (value: unknown) => void = () => {};
    mockSubmitAsk.mockReturnValue({ unwrap: () => new Promise((resolve) => (finish = resolve)) });
    mockRows = [waiverRow];
    render(<ReviewQueuePage />);
    openNeedsYou();
    await submit();
    close();
    openNeedsYou();
    await submit();
    expect(mockSubmitAsk).toHaveBeenCalledTimes(1);

    close();
    await act(async () => finish({ applied: true, results: [{ questionId: "ac1", status: "refused", reason: "Changed." }] }));
    openNeedsYou();
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toHaveTextContent("Changed.");
  });

  it("keeps a mirrored send's error across close", async () => {
    mockRows = [{ ...mirroredRow, source: "agent_mcp" }];
    mockAnswer.mockReturnValue(rejected("offline"));
    render(<ReviewQueuePage />);
    openNeedsYou();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "SQLite" })));
    close();
    openNeedsYou();
    expect(screen.getByTestId("guidance-answer-error-dismiss-mirrored")).toBeInTheDocument();
  });

  it.each([
    ["the effect is refused", () => resolved({ applied: true, results: [{ questionId: "ac1", status: "refused", reason: "Changed." }] })],
    ["the send fails", () => rejected("offline")],
  ])("keeps the chip after close when %s and the row leaves, until reopened", async (_, response) => {
    let finish: () => void = () => {};
    mockSubmitAsk.mockReturnValue({
      unwrap: () => new Promise((resolve, reject) => (finish = () => response().unwrap().then(resolve, reject))),
    });
    mockRows = [waiverRow];
    const { rerender } = render(<ReviewQueuePage />);
    openNeedsYou();
    await submit();
    close();
    await act(async () => finish());
    mockRows = [];
    rerender(<ReviewQueuePage />);
    expect(screen.getByTestId("lane-chip-needs-you")).toHaveTextContent("check answer");
    openNeedsYou();
    expect(screen.getByTestId("ask-result-ask-waivers:ac1")).toBeInTheDocument();
    close();
    expect(screen.queryByTestId("lane-chip-needs-you")).not.toBeInTheDocument();
  });

  it("opens the unread failed entry from the chip", async () => {
    let fail: () => void = () => {};
    mockAnswer.mockReturnValue({ unwrap: () => new Promise((_, reject) => (fail = () => reject({ error: "offline" }))) });
    const { rerender } = render(<ReviewQueuePage />);
    openNeedsYou();
    openEntry("item:item-old");
    tap("old-yesno:legacy", "yes");
    await submit();
    close();
    await act(async () => fail());
    mockRows = [waiverRow];
    rerender(<ReviewQueuePage />);
    openNeedsYou();
    expect(screen.getByTestId("ask-result-old-yesno:legacy")).toHaveTextContent("Unconfirmed");
  });

  it("keeps the chip for a mirrored send that fails after close", async () => {
    let fail: () => void = () => {};
    mockAnswer.mockReturnValue({ unwrap: () => new Promise((_, reject) => (fail = () => reject({ error: "offline" }))) });
    mockRows = [{ ...mirroredRow, source: "agent_mcp" }];
    const { rerender } = render(<ReviewQueuePage />);
    openNeedsYou();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "SQLite" })));
    close();
    await act(async () => fail());
    mockRows = [];
    rerender(<ReviewQueuePage />);
    openNeedsYou();
    expect(screen.getByTestId("guidance-answer-error-dismiss-mirrored")).toBeInTheDocument();
    close();
    expect(screen.queryByTestId("lane-chip-needs-you")).not.toBeInTheDocument();
  });

  it("goes on past a Needs you entry with the next ] instead of restarting", () => {
    mockRows = [waiverRow, planRow];
    render(<ReviewQueuePage />);
    const next = () => fireEvent.keyDown(window, { key: "]" });
    next();
    expect(screen.getByTestId("ask-question-ask-waivers:ac1")).toBeInTheDocument();
    close();
    next();
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
    close();
    next();
    expect(screen.getByTestId("ask-question-ask-waivers:ac1")).toBeInTheDocument();
  });

  it("steps into Needs you with ] once rows have loaded", () => {
    mockRows = [];
    const { rerender } = render(<ReviewQueuePage />);
    const next = () => fireEvent.keyDown(window, { key: "]" });
    next();
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
    mockRows = [planRow];
    rerender(<ReviewQueuePage />);
    next();
    expect(screen.getByTestId("ask-question-ask-plan:plan")).toBeInTheDocument();
  });

  it("counts only its own entries on the chip beside another lane", () => {
    mockBacklog = [{ id: "other", title: "Not asked" }];
    render(<ReviewQueuePage />);
    expect(screen.getByTestId("lane-chip-needs-you").textContent).toBe("Needs you 2");
    expect(screen.getByTestId("lane-chip-plans")).toBeInTheDocument();
  });
});
