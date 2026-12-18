/**
 * ReviewQueuePanel density seam (review_queue_dense_layout): legacy markup unchanged, dense renders
 * ReviewQueueRow with the legacy testid contract and the same action handlers.
 */
import React from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { ReviewQueuePanel } from "../ReviewQueuePanel";
import { makeApprovalItem, makeReviewItem } from "../queue/__tests__/queueFixtures";
import type { ReviewItem } from "@/gen/session/v1/types_pb";

const mockApprove = jest.fn().mockResolvedValue(undefined);
const mockAcknowledge = jest.fn().mockResolvedValue(undefined);
let mockSearchParams = new URLSearchParams();

jest.mock("@/lib/analytics", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));
jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ push: jest.fn(), replace: jest.fn(), back: jest.fn(), forward: jest.fn() }),
  usePathname: () => "/",
  useSearchParams: () => mockSearchParams,
  useParams: () => ({}),
}));
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: jest.fn() }));
jest.mock("@/lib/contexts/ApprovalsContext", () => ({
  useApprovalsContext: () => ({ pendingApprovals: [], approve: mockApprove, deny: jest.fn(), clearForSession: jest.fn(), clearedSessions: new Set() }),
}));
jest.mock("@/lib/contexts/SessionServiceContext", () => ({
  useSessionServiceContext: () => ({ draftPullRequest: jest.fn(), createPullRequest: jest.fn(), sessions: [] }),
}));
jest.mock("@/lib/features/sessionMultiPr", () => ({ useSessionMultiPR: () => false }));
jest.mock("@/lib/hooks/useGenerateRule", () => ({
  useGenerateRule: () => ({ suggestions: [], loading: false, error: null, generate: jest.fn(), cancel: jest.fn(), clear: jest.fn() }),
}));
jest.mock("../CreatePullRequestModal", () => ({ CreatePullRequestModal: () => null }));
jest.mock("../SuggestedRuleCard", () => ({ SuggestedRuleCard: () => null }));

import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";

function provide(items: ReviewItem[]) {
  (useReviewQueueContext as jest.Mock).mockReturnValue({
    items, totalItems: items.length, loading: false, error: null, lastUpdatedAt: Date.now(),
    byPriority: new Map(), byReason: new Map(), averageAgeSeconds: 0, oldestAgeSeconds: 0,
    refresh: jest.fn(), acknowledgeSession: mockAcknowledge, acknowledgeSessions: jest.fn().mockResolvedValue({ failed: [] }),
    autoResolvedRules: {},
  });
}

const items = [makeApprovalItem("sess-9", { risk_level: "high" }), makeReviewItem({ sessionId: "sess-2", sessionName: "Idle two" })];

beforeEach(() => { jest.clearAllMocks(); provide(items); });

describe("ReviewQueuePanel density seam", () => {
  it("renders the same DOM for density=legacy as for the default (flag off)", () => {
    const off = render(<ReviewQueuePanel />);
    const offHtml = off.container.innerHTML;
    off.unmount();
    const legacy = render(<ReviewQueuePanel density="legacy" />);
    expect(legacy.container.innerHTML).toBe(offHtml);
    expect(legacy.container.querySelector('[role="list"]')).toBeNull();
    expect(screen.queryByTestId("queue-live-region")).toBeNull();
  });

  it("dense renders rows in a list with the legacy testids", () => {
    render(<ReviewQueuePanel density="dense" />);
    const list = screen.getAllByRole("list")[0];
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(screen.getByTestId("review-item-sess-9")).toHaveAttribute("aria-keyshortcuts", expect.stringContaining("Home"));
    expect(screen.getByTestId("review-item-sess-9")).toBeInTheDocument();
    expect(screen.getByTestId("review-item-sess-2")).toBeInTheDocument();
    expect(screen.getByTestId("queue-live-region")).toBeInTheDocument();
  });

  it("dense shows actions only on the current row and Approve calls the legacy handler", () => {
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("current-item")).toHaveAttribute("data-session-id", "sess-9");
    expect(screen.queryByTestId("acknowledge-sess-2")).toBeNull();
    fireEvent.click(screen.getByTestId("approve-sess-9"));
    expect(mockApprove).toHaveBeenCalledTimes(1);
    expect(mockApprove).toHaveBeenCalledWith("appr-sess-9");
  });

  it("dense moves the actions to the focused row", () => {
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("approve-sess-9")).toBeInTheDocument();
    fireEvent.focus(screen.getByTestId("review-item-sess-2"));
    expect(screen.queryByTestId("approve-sess-9")).toBeNull();
    expect(screen.getByTestId("acknowledge-sess-2")).toBeInTheDocument();
  });

  it("dense opens a session when its row is clicked", () => {
    const onSessionClick = jest.fn();
    render(<ReviewQueuePanel density="dense" onSessionClick={onSessionClick} />);
    fireEvent.click(screen.getByTestId("review-item-sess-2"));
    expect(onSessionClick).toHaveBeenCalledWith("sess-2");
  });

  it("dense has one tab stop across the rows", () => {
    render(<ReviewQueuePanel density="dense" />);
    const rows = [screen.getByTestId("review-item-sess-9"), screen.getByTestId("review-item-sess-2")];
    expect(rows.filter((r) => r.tabIndex === 0)).toHaveLength(1);
  });
});
