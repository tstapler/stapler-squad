/** `ask_owner` stage:ui on the page: "Needs you" in both layouts, submission with per-answer results, `?ask=`. */
import React from "react";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { legacyWaiverRow, legacyYesNoRow, planRow, waiverRow } from "@/components/needs-you/fixtures";
import { choiceTestId } from "@/components/needs-you/testIds";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";

let mockDensity: "dense" | "legacy" = "legacy";
let mockFlagOn = true;
let mockRows: PlainGuidanceRequest[] = [];
let mockAskParam: string | null = null;
let mockBacklog: { id: string; title: string }[] = [];

const resolved = (value: unknown) => ({ unwrap: () => Promise.resolve(value) });
const mockSubmitAsk = jest.fn();
const mockAnswer = jest.fn();

jest.mock("@/lib/hooks/useFeatureFlagValue", () => ({
  useFeatureFlagValue: (name: string, scope?: string) => name === "ask_owner" && scope === "stage:ui" && mockFlagOn,
}));
jest.mock("@/lib/api/guidanceApi", () => ({
  useListAllPendingGuidanceRequestsQuery: () => ({ data: mockRows }),
  useAnswerGuidanceRequestMutation: () => [mockAnswer, {}],
  useSubmitAskMutation: () => [mockSubmitAsk, {}],
}));
jest.mock("@/lib/features/reviewQueueFlags", () => ({
  useReviewQueueFlags: () => ({ density: mockDensity, prefetchCap: 0 }),
}));
jest.mock("@/lib/nav", () => ({
  useSearchParams: () => ({ get: (k: string) => (k === "ask" ? mockAskParam : null) }),
  useRouter: () => ({ push: jest.fn(), replace: jest.fn(), back: jest.fn() }),
  Link: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
}));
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
  mockAskParam = null;
  mockBacklog = [];
  mockRows = [waiverRow, legacyYesNoRow];
  mockSubmitAsk.mockReturnValue(
    resolved({ applied: true, results: [{ questionId: "ac1", status: "refused", reason: "The criterion changed, ask me again." }] })
  );
  mockAnswer.mockReturnValue(resolved({ applied: true }));
});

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
    mockAskParam = "ask-plan";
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
    mockAskParam = "ask-waivers";
    mockRows = [waiverRow, legacyWaiverRow]; // the second is an owner-action request, which the old list shows
    render(<ReviewQueuePage />);
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("needs-you-overlay")).not.toBeInTheDocument();
    expect(screen.queryByTestId("lane-chip-needs-you")).not.toBeInTheDocument();
    expect(screen.getByTestId(density === "dense" ? "lane-chip-questions" : "owner-action-section")).toBeInTheDocument();
  });
});
