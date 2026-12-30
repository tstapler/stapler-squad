// @jest-environment jsdom
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import ReviewQueuePage from "../page";

let mockPending: Array<Record<string, unknown>> = [];

const mockRouter = { push: jest.fn(), replace: jest.fn() };
const mockSearchParams = { get: () => null };
jest.mock("@/lib/nav", () => ({
  Link: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: jest.fn() }));
jest.mock("@/lib/hooks/useKeyboard", () => ({ useKeyboard: jest.fn() }));
const mockWatch = { items: [], connectionState: "live" };
jest.mock("@/lib/hooks/useWatchBacklogItems", () => ({ useWatchBacklogItems: () => mockWatch }));
const mockIndex = { index: new Map() };
jest.mock("@/lib/hooks/useBacklogService", () => ({ useBacklogSessionIndex: () => mockIndex }));
const mockAnswer = jest.fn(() => ({ unwrap: () => Promise.resolve({ applied: true }) }));
const mockMutation = [mockAnswer, {}];
let mockDensity = "comfortable";
jest.mock("@/lib/features/reviewQueueFlags", () => ({
  ...jest.requireActual("@/lib/features/reviewQueueFlags"),
  useReviewQueueFlags: () => ({ density: mockDensity, prefetchCap: 0 }),
}));
jest.mock("@/lib/api/guidanceApi", () => ({
  useAnswerGuidanceRequestMutation: () => mockMutation,
  useListAllPendingGuidanceRequestsQuery: () => ({ data: mockPending }),
}));
jest.mock("@/components/sessions/ReviewQueuePanel", () => ({ ReviewQueuePanel: ({ denseChrome }: { denseChrome?: { lanes: React.ReactNode } }) => <div>{denseChrome?.lanes}</div> }));
jest.mock("@/components/sessions/SessionDetail", () => ({ SessionDetail: () => <div /> }));
const mockQueueCtx = { acknowledgeSession: jest.fn(), items: [] };
const mockSessionCtx = { sessions: [] };
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: () => mockQueueCtx }));
jest.mock("@/lib/contexts/SessionServiceContext", () => ({ useSessionServiceContext: () => mockSessionCtx }));

const req = (over: Record<string, unknown>) => ({
  id: "g1", scope: "backlog-item", itemId: "item-1", questionText: "[Owner action] approve the waiver?",
  options: ["yes please"], questionType: "multiple-choice", ...over,
});

describe("review queue Pending Questions section", () => {
  it("lists only pending request_owner_action requests", () => {
    mockPending = [req({}), req({ id: "g2", questionText: "ordinary question" })];
    render(<ReviewQueuePage />);
    expect(screen.getByTestId("owner-action-section")).toBeInTheDocument();
    expect(screen.getByTestId("owner-action-item-g1")).toHaveTextContent("approve the waiver?");
    expect(screen.queryByTestId("owner-action-item-g2")).not.toBeInTheDocument();
  });

  it("renders no section when nothing is waiting on the owner", () => {
    mockPending = [req({ id: "g2", questionText: "ordinary question" })];
    render(<ReviewQueuePage />);
    expect(screen.queryByTestId("owner-action-section")).not.toBeInTheDocument();
  });

  it.each(["comfortable", "dense"])("answers with typed text in the %s layout", async (density) => {
    mockDensity = density;
    mockPending = [req({})];
    render(<ReviewQueuePage />);
    if (density === "dense") fireEvent.click(screen.getByRole("button", { name: /Questions/ }));
    fireEvent.change(screen.getByTestId("guidance-answer-input-g1"), { target: { value: "do it differently" } });
    fireEvent.click(screen.getByTestId("guidance-answer-submit-g1"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "g1", answer: "do it differently", freeForm: true }));
  });

  describe.each(["comfortable", "dense"])("failed answers in the %s layout", (density) => {
    it.each([
      ["applied:false", () => Promise.resolve({ applied: false })],
      ["a rejection", () => Promise.reject(new Error("boom"))],
    ])("shows an alert naming the question on %s", async (_name, unwrap) => {
      mockDensity = density;
      mockPending = [req({})];
      mockAnswer.mockImplementationOnce(() => ({ unwrap }));
      render(<ReviewQueuePage />);
      if (density === "dense") fireEvent.click(screen.getByRole("button", { name: /Questions/ }));
      fireEvent.click(screen.getByTestId("guidance-answer-option-g1-yes please"));
      expect(await screen.findByTestId("guidance-answer-error-g1")).toHaveTextContent("approve the waiver?");
      expect(screen.getByTestId("guidance-answer-error-g1")).toHaveAttribute("role", "alert");
    });
  });

  it("keeps a typed draft across closing the dense lane, and clears it once applied", async () => {
    mockDensity = "dense";
    mockPending = [req({})];
    render(<ReviewQueuePage />);
    const toggle = () => fireEvent.click(screen.getByRole("button", { name: /Questions/ }));
    toggle();
    fireEvent.change(screen.getByTestId("guidance-answer-input-g1"), { target: { value: "half typed" } });
    toggle();
    expect(screen.queryByTestId("guidance-answer-input-g1")).not.toBeInTheDocument();
    toggle();
    expect(screen.getByTestId("guidance-answer-input-g1")).toHaveValue("half typed");
    fireEvent.click(screen.getByTestId("guidance-answer-submit-g1"));
    await waitFor(() => expect(screen.getByTestId("guidance-answer-input-g1")).toHaveValue(""));
  });
});
