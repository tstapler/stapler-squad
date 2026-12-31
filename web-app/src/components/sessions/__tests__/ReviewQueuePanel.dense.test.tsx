/**
 * ReviewQueuePanel density seam (review_queue_dense_layout): legacy markup unchanged, dense renders
 * ReviewQueueRow with the legacy testid contract and the same action handlers.
 */
import React from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import axe from "axe-core";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { ReviewQueuePanel } from "../ReviewQueuePanel";
import { QueueDenseChrome } from "../queue/QueueDenseChrome";
import { makeApprovalItem, makeReviewItem } from "../queue/__tests__/queueFixtures";
import { Priority, type ReviewItem } from "@/gen/session/v1/types_pb";

const mockApprove = jest.fn().mockResolvedValue(undefined);
const mockDeny = jest.fn().mockResolvedValue(undefined);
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
  useApprovalsContext: () => ({ pendingApprovals: [], approve: mockApprove, deny: mockDeny, clearForSession: jest.fn(), clearedSessions: new Set() }),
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

function provide(items: ReviewItem[], over: Record<string, unknown> = {}) {
  (useReviewQueueContext as jest.Mock).mockReturnValue({
    items, totalItems: items.length, loading: false, error: null, lastUpdatedAt: Date.now(),
    byPriority: new Map(), byReason: new Map(), averageAgeSeconds: 0, oldestAgeSeconds: 0,
    refresh: jest.fn(), acknowledgeSession: mockAcknowledge, acknowledgeSessions: jest.fn().mockResolvedValue({ failed: [] }),
    autoResolvedRules: {}, ...over,
  });
}

const items = [makeApprovalItem("sess-9", { risk_level: "high" }), makeReviewItem({ sessionId: "sess-2", sessionName: "Idle two" })];
const fiveItems = ["a", "b", "c", "d", "e"].map((id) => makeReviewItem({ sessionId: id, sessionName: `Item ${id}` }));

beforeEach(() => {
  jest.clearAllMocks();
  mockSearchParams = new URLSearchParams();
  mockApprove.mockReset().mockResolvedValue(undefined);
  mockDeny.mockReset().mockResolvedValue(undefined);
  mockAcknowledge.mockReset().mockResolvedValue(undefined);
  provide(items);
});
afterEach(() => jest.useRealTimers());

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

describe("ReviewQueuePanel re-entry", () => {
  it("shows a session that left the queue and asked again, instead of hiding it behind the new-items banner", () => {
    const { rerender } = render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("review-item-sess-9")).toBeInTheDocument();
    provide([items[1]]);
    rerender(<ReviewQueuePanel density="dense" />);
    expect(screen.queryByTestId("review-item-sess-9")).toBeNull();
    provide(items);
    rerender(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("review-item-sess-9")).toBeInTheDocument();
    expect(screen.queryByText(/new item/i)).toBeNull();
  });

  it("still holds a session that was never in the list behind the new-items banner", () => {
    provide([items[1]]);
    const { rerender } = render(<ReviewQueuePanel density="dense" />);
    provide(items);
    rerender(<ReviewQueuePanel density="dense" />);
    expect(screen.queryByTestId("review-item-sess-9")).toBeNull();
  });
});

describe("ReviewQueuePanel dense feedback and gating", () => {
  const setOnline = (online: boolean) => Object.defineProperty(window.navigator, "onLine", { value: online, configurable: true });
  afterEach(() => setOnline(true));

  it("disables Approve and Deny with Needs connection while offline", () => {
    setOnline(false);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("approve-sess-9")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("deny-sess-9")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Needs connection");
  });

  it("sends nothing when a blocked Approve or Deny is clicked", () => {
    setOnline(false);
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("approve-sess-9"));
    fireEvent.click(screen.getByTestId("deny-sess-9"));
    expect(mockApprove).not.toHaveBeenCalled();
    expect(mockDeny).not.toHaveBeenCalled();
  });

  it("disables writes with Needs fresh data once a failing refresh is over 4 minutes old, and not before", () => {
    provide(items, { error: new Error("poll failed"), lastUpdatedAt: Date.now() - 100_000 });
    const { unmount } = render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("approve-sess-9")).not.toHaveAttribute("aria-disabled");
    unmount();
    provide(items, { error: new Error("poll failed"), lastUpdatedAt: Date.now() - 300_000 });
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("approve-sess-9")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Needs fresh data");
  });

  it("does not acknowledge away a newer approval raised on the session while the decision was in flight", async () => {
    let finish!: () => void;
    mockApprove.mockReturnValueOnce(new Promise<void>((res) => { finish = res; }));
    const view = render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("approve-sess-9"));
    provide([makeApprovalItem("sess-9", { pending_approval_id: "appr-newer" }), items[1]]);
    view.rerender(<ReviewQueuePanel density="dense" />);
    await act(async () => { finish(); });
    expect(mockAcknowledge).not.toHaveBeenCalledWith("sess-9");
  });

  it("blocks a double submit and shows Sending while the approval is in flight", async () => {
    let finish!: () => void;
    mockApprove.mockReturnValueOnce(new Promise<void>((res) => { finish = res; }));
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("approve-sess-9"));
    expect(screen.getByTestId("approve-sess-9")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Sending");
    fireEvent.click(screen.getByTestId("approve-sess-9"));
    expect(mockApprove).toHaveBeenCalledTimes(1);
    await act(async () => { finish(); });
    expect(mockAcknowledge).toHaveBeenCalledWith("sess-9");
    // Still on screen until the queue drops it: Deny must not be live for a second decision.
    expect(screen.getByTestId("deny-sess-9")).toHaveAttribute("aria-disabled", "true");
  });

  it("warns on the row when the approval command was cut off by the server cap", () => {
    provide([makeApprovalItem("sess-9", {}, { askSnippet: `${"x".repeat(159)}…` })]);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("row-ask-truncated-sess-9")).toHaveTextContent("cut off");
  });

  it("keeps the item and offers Retry after a failed approval", async () => {
    mockApprove.mockRejectedValueOnce(new Error("network down"));
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("approve-sess-9")); });
    expect(mockAcknowledge).not.toHaveBeenCalled();
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Could not send");
    await act(async () => { fireEvent.click(screen.getByText("Retry")); });
    expect(mockApprove).toHaveBeenCalledTimes(2);
    expect(mockAcknowledge).toHaveBeenCalledWith("sess-9");
  });

  it("treats an already-resolved approval as handled, without error styling", async () => {
    mockApprove.mockRejectedValueOnce(new ConnectError("approval not found", Code.NotFound));
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("approve-sess-9")); });
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Already handled");
    expect(mockAcknowledge).toHaveBeenCalledWith("sess-9");
  });

  it("legacy density keeps Approve enabled offline (gating is dense only)", () => {
    setOnline(false);
    render(<ReviewQueuePanel />);
    expect(screen.getByTestId("approve-sess-9")).not.toHaveAttribute("aria-disabled");
    expect(screen.queryByTestId("queue-decision-note")).toBeNull();
  });
});

describe("ReviewQueuePanel dense skip with Undo", () => {
  beforeEach(() => { jest.useFakeTimers(); provide([items[1], makeReviewItem({ sessionId: "sess-3", sessionName: "Idle three" })]); });
  afterEach(() => jest.useRealTimers());

  it("moves focus back to the restored row on Undo", () => {
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("acknowledge-sess-2"));
    act(() => { jest.advanceTimersByTime(50); });
    expect(document.activeElement).toBe(screen.getByTestId("review-item-sess-3"));
    fireEvent.click(screen.getByTestId("queue-undo"));
    act(() => { jest.advanceTimersByTime(50); });
    expect(document.activeElement).toBe(screen.getByTestId("review-item-sess-2"));
  });

  it("dismisses the resolved-elsewhere notice", () => {
    const { rerender } = render(<ReviewQueuePanel density="dense" />);
    provide([items[1]]);
    rerender(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss message" }));
    expect(screen.queryByTestId("queue-snackbar")).toBeNull();
  });

  it("removes the row at once, writes after the window and Undo restores without a write", async () => {
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("acknowledge-sess-2"));
    expect(screen.queryByTestId("review-item-sess-2")).toBeNull();
    expect(screen.getByTestId("queue-snackbar")).toHaveTextContent("Skipped 1 item");
    expect(mockAcknowledge).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("queue-undo"));
    expect(screen.getByTestId("review-item-sess-2")).toBeInTheDocument();
    await act(async () => { jest.advanceTimersByTime(10_000); });
    expect(mockAcknowledge).not.toHaveBeenCalled();
  });

  it("acknowledges once the window passes", async () => {
    const onAcknowledged = jest.fn();
    render(<ReviewQueuePanel density="dense" onAcknowledged={onAcknowledged} />);
    fireEvent.click(screen.getByTestId("acknowledge-sess-2"));
    await act(async () => { jest.advanceTimersByTime(6_000); });
    expect(mockAcknowledge).toHaveBeenCalledWith("sess-2");
    expect(onAcknowledged).toHaveBeenCalledWith("sess-2");
  });

  it("Skip all confirms the count, then removes every skippable row under one Undo", async () => {
    const confirm = jest.spyOn(window, "confirm").mockReturnValue(true);
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("queue-strip-more"));
    fireEvent.click(screen.getByTestId("skip-all-visible"));
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("Skip all 2 visible items"));
    expect(screen.queryByTestId("review-item-sess-2")).toBeNull();
    expect(screen.queryByTestId("review-item-sess-3")).toBeNull();
    expect(screen.getByTestId("queue-snackbar")).toHaveTextContent("Skipped 2 items");
    fireEvent.click(screen.getByTestId("queue-undo"));
    expect(screen.getByTestId("review-item-sess-3")).toBeInTheDocument();
    expect(mockAcknowledge).not.toHaveBeenCalled();
    confirm.mockRestore();
  });

  it("reports partial failure when the server refuses some skips", async () => {
    mockAcknowledge.mockImplementation((id: string) => (id === "sess-3" ? Promise.reject(new Error("nope")) : Promise.resolve()));
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("acknowledge-sess-2"));
    fireEvent.focus(screen.getByTestId("review-item-sess-3"));
    fireEvent.click(screen.getByTestId("acknowledge-sess-3"));
    await act(async () => { jest.advanceTimersByTime(7_000); });
    expect(screen.getByTestId("queue-snackbar")).toHaveTextContent("1 could not be skipped");
    expect(screen.getByTestId("review-item-sess-3")).toBeInTheDocument();
  });

  it("does not acknowledge away a different ask that arrived on the session during the Undo window", async () => {
    const view = render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("acknowledge-sess-2"));
    const raised = makeApprovalItem("sess-2", {}, { sessionName: "Idle two" });
    provide([raised, makeReviewItem({ sessionId: "sess-3", sessionName: "Idle three" })]);
    view.rerender(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("review-item-sess-2")).toBeInTheDocument();
    await act(async () => { jest.advanceTimersByTime(7_000); });
    expect(mockAcknowledge).not.toHaveBeenCalledWith("sess-2");
    expect(screen.getByTestId("review-item-sess-2")).toBeInTheDocument();
  });

  it("legacy skip still acknowledges immediately with no snackbar", async () => {
    render(<ReviewQueuePanel />);
    await act(async () => { fireEvent.click(screen.getByTestId("acknowledge-sess-2")); });
    expect(mockAcknowledge).toHaveBeenCalledWith("sess-2");
    expect(screen.queryByTestId("queue-snackbar")).toBeNull();
  });
});

describe("ReviewQueuePanel dense accessibility", () => {
  it("names every list distinctly and counts the items in the name", () => {
    provide([...items, makeReviewItem({ sessionId: "info-1", sessionName: "Info", priority: Priority.LOW })]);
    render(<ReviewQueuePanel density="dense" />);
    const names = screen.getAllByRole("list").map((l) => l.getAttribute("aria-label"));
    expect(new Set(names).size).toBe(names.length);
    expect(names[0]).toBe("Needs a decision, 2 items");
  });

  it("marks an auto-resolved row aria-disabled, and activating it does not open the session", () => {
    const onSessionClick = jest.fn();
    provide(items, { autoResolvedRules: { "sess-2": "safe-reads" } });
    render(<ReviewQueuePanel density="dense" onSessionClick={onSessionClick} />);
    const row = screen.getByTestId("review-item-sess-2");
    expect(row).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(row);
    expect(onSessionClick).not.toHaveBeenCalled();
    expect(screen.getByTestId("review-item-sess-9")).not.toHaveAttribute("aria-disabled");
  });

  it("announces Item N of M by queue position, the same wording and count as the detail header", () => {
    jest.useFakeTimers();
    provide(fiveItems);
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.focus(screen.getByTestId("review-item-c"));
    act(() => { jest.advanceTimersByTime(500); });
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("Item 3 of 5");
  });

  it("re-announces the identical position when the same row is focused again", () => {
    jest.useFakeTimers();
    provide(fiveItems);
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.focus(screen.getByTestId("review-item-c"));
    act(() => { jest.advanceTimersByTime(500); });
    const first = screen.getByTestId("queue-live-region").firstElementChild;
    fireEvent.focus(screen.getByTestId("review-item-b"));
    fireEvent.focus(screen.getByTestId("review-item-c"));
    act(() => { jest.advanceTimersByTime(500); });
    const second = screen.getByTestId("queue-live-region").firstElementChild;
    expect(second).not.toBe(first);
    expect(second).toHaveTextContent("Item 3 of 5");
  });

  it("moves focus to the new row 3 and announces Resolved elsewhere when the focused row 3 of 5 vanishes", () => {
    jest.useFakeTimers();
    provide(fiveItems);
    const { rerender } = render(<ReviewQueuePanel density="dense" />);
    act(() => screen.getByTestId("review-item-c").focus());
    provide(fiveItems.filter((i) => i.sessionId !== "c"));
    rerender(<ReviewQueuePanel density="dense" />);
    act(() => { jest.advanceTimersByTime(500); });
    expect(screen.getByTestId("review-item-d")).toHaveFocus();
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("Resolved elsewhere. Item 3 of 4");
    expect(screen.getByTestId("queue-snackbar")).toHaveTextContent("Resolved elsewhere");
  });
});

function matchPhone(matches: boolean) {
  window.matchMedia = jest.fn().mockImplementation((query: string) => ({
    matches: query.includes("max-width: 899px") && matches, media: query, onchange: null,
    addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn(),
  }));
}

describe("ReviewQueuePanel dense strip", () => {
  it("replaces the legacy header, stats, callout and filter toggle row with one strip", () => {
    provide(items, { oldestAgeSeconds: BigInt(1900) });
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("queue-strip")).toBeInTheDocument();
    expect(screen.getByTestId("queue-strip-count")).toHaveTextContent("2 need you");
    expect(screen.getByText("oldest 31m")).toBeInTheDocument();
    for (const gone of ["review-queue-badge", "queue-statistics", "total-items", "review-queue-staleness"]) expect(screen.queryByTestId(gone)).toBeNull();
    expect(screen.queryByText(/Oldest item:/)).toBeNull();
  });

  it("keeps the legacy header for flag off (no strip)", () => {
    render(<ReviewQueuePanel />);
    expect(screen.queryByTestId("queue-strip")).toBeNull();
    expect(screen.getByTestId("review-queue-badge")).toBeInTheDocument();
  });

  it("holds auto-advance, refresh and skip all behind the overflow menu", () => {
    const onAutoAdvanceChange = jest.fn();
    const refresh = jest.fn();
    provide(items, { refresh });
    render(<ReviewQueuePanel density="dense" autoAdvance onAutoAdvanceChange={onAutoAdvanceChange} />);
    expect(screen.queryByTestId("queue-strip-menu")).toBeNull();
    fireEvent.click(screen.getByTestId("queue-strip-more"));
    expect(screen.getByRole("menuitemcheckbox", { name: /Auto-advance/ })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(screen.getByRole("menuitemcheckbox", { name: /Auto-advance/ }));
    expect(onAutoAdvanceChange).toHaveBeenCalledWith(false);
    fireEvent.click(screen.getByTestId("queue-menu-refresh"));
    expect(refresh).toHaveBeenCalled();
    expect(screen.queryByTestId("queue-strip-menu")).toBeNull();
  });

  it("Escape closes the menu and returns focus to its trigger", () => {
    render(<ReviewQueuePanel density="dense" />);
    const trigger = screen.getByTestId("queue-strip-more");
    fireEvent.click(trigger);
    fireEvent.keyDown(screen.getByRole("menuitem", { name: "Refresh" }), { key: "Escape" });
    expect(screen.queryByTestId("queue-strip-menu")).toBeNull();
    expect(trigger).toHaveFocus();
  });

  it("shows the stale status with Retry in the single slot instead of the legacy staleness line", () => {
    const refresh = jest.fn();
    provide(items, { error: new Error("down"), lastUpdatedAt: Date.now() - 125_000, refresh });
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("queue-status-slot")).toHaveTextContent("Showing data from 2m ago");
    expect(screen.queryByTestId("review-queue-staleness")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(refresh).toHaveBeenCalled();
  });

  it("opens the existing filter controls in a sheet, keeps their testids, and Done returns focus to the Filter button", async () => {
    render(<ReviewQueuePanel density="dense" />);
    const filter = screen.getByTestId("queue-strip-filter");
    filter.focus();
    fireEvent.click(filter);
    const sheet = screen.getByTestId("queue-filter-sheet");
    expect(within(sheet).getByTestId("review-queue-search")).toBeInTheDocument();
    fireEvent.change(within(sheet).getByTestId("review-queue-search"), { target: { value: "idle" } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Done" }));
    expect(screen.queryByTestId("queue-filter-sheet")).toBeNull();
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    expect(filter).toHaveFocus();
  });

  it("renders no lane row when no lane has entries", () => {
    render(<ReviewQueuePanel density="dense" denseChrome={{ lanes: <QueueDenseChrome ownerActionRequests={[]} answering={{ busyIds: new Set<string>(), errors: {}, drafts: {}, setDraft: jest.fn(), dismissError: jest.fn(), submitAnswer: jest.fn() }} planReviewItems={[]} workingSessions={[]} onOpenBacklogItem={jest.fn()} onOpenSession={jest.fn()} /> }} />);
    expect(screen.queryByTestId("queue-dense-chrome")).toBeNull();
  });

  it("the Filter button announces a dialog and its state", () => {
    render(<ReviewQueuePanel density="dense" />);
    const filter = screen.getByTestId("queue-strip-filter");
    expect(filter).toHaveAttribute("aria-haspopup", "dialog");
    expect(filter).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(filter);
    expect(filter).toHaveAttribute("aria-expanded", "true");
  });

  it("closes the menu when focus leaves it", () => {
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("queue-strip-more"));
    expect(screen.getByTestId("queue-strip-more")).toHaveAttribute("aria-controls");
    fireEvent.blur(screen.getByRole("menuitem", { name: "Refresh" }), { relatedTarget: document.body });
    expect(screen.queryByTestId("queue-strip-menu")).toBeNull();
  });

  it("renders the lane chips given by the page directly under the strip", () => {
    render(<ReviewQueuePanel density="dense" denseChrome={{ lanes: <div data-testid="lanes-slot" /> }} />);
    const strip = screen.getByTestId("queue-strip");
    expect(strip.compareDocumentPosition(screen.getByTestId("lanes-slot")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

describe("ReviewQueuePanel dense Create Rule", () => {
  it("shows the compact Rule label (accessible name stays Create Rule) beside the selected approval", () => {
    matchPhone(false);
    render(<ReviewQueuePanel density="dense" />);
    const button = screen.getByRole("button", { name: "Create Rule" });
    expect(button).toHaveTextContent("✦ Rule");
    expect(button).not.toHaveTextContent("Create Rule");
  });
});

describe("ReviewQueuePanel dense phone tray", () => {
  afterEach(() => {
    matchPhone(false);
    Object.defineProperty(window.navigator, "onLine", { value: true, configurable: true });
  });

  it("renders no tray above the phone width", () => {
    matchPhone(false);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.queryByTestId("queue-list-tray")).toBeNull();
  });

  it("publishes the tray height for the toast dock and clears it on unmount", () => {
    matchPhone(true);
    const { unmount } = render(<ReviewQueuePanel density="dense" />);
    expect(document.documentElement.style.getPropertyValue("--queue-tray-height")).toMatch(/^\d+px$/);
    unmount();
    expect(document.documentElement.style.getPropertyValue("--queue-tray-height")).toBe("");
  });

  it("approves the highlighted approval through the same decision runner as the row button", async () => {
    matchPhone(true);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("queue-list-tray-label")).toHaveTextContent("Item 1 of 2");
    await act(async () => { fireEvent.click(screen.getByTestId("queue-approve-sess-9")); });
    expect(mockApprove).toHaveBeenCalledTimes(1);
    expect(mockApprove).toHaveBeenCalledWith("appr-sess-9");
  });

  it("acts on the row the operator moved to: Skip and Open for a non-approval", async () => {
    matchPhone(true);
    const onSessionClick = jest.fn();
    render(<ReviewQueuePanel density="dense" onSessionClick={onSessionClick} />);
    await act(async () => {
      fireEvent.click(screen.getByTestId("queue-list-tray-next"));
      await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
    });
    expect(screen.getByTestId("queue-list-tray")).toHaveAttribute("data-session-id", "sess-2");
    expect(screen.queryByTestId("queue-approve-sess-2")).toBeNull();
    fireEvent.click(screen.getByTestId("queue-open-sess-2"));
    expect(onSessionClick).toHaveBeenCalledWith("sess-2");
    fireEvent.click(screen.getByTestId("queue-skip-sess-2"));
    expect(screen.getByTestId("queue-snackbar")).toHaveTextContent("Skipped 1 item");
  });

  it("denies the highlighted approval with Deny, never Approve", async () => {
    matchPhone(true);
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("queue-deny-sess-9")); });
    expect(mockDeny).toHaveBeenCalledWith("appr-sess-9");
    expect(mockApprove).not.toHaveBeenCalled();
  });

  it("wraps Previous from the first item to the last and Next from the last to the first", async () => {
    matchPhone(true);
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("queue-list-tray-prev")); await new Promise((r) => requestAnimationFrame(() => r(null))); });
    expect(screen.getByTestId("queue-list-tray")).toHaveAttribute("data-session-id", "sess-2");
    await act(async () => { fireEvent.click(screen.getByTestId("queue-list-tray-next")); await new Promise((r) => requestAnimationFrame(() => r(null))); });
    expect(screen.getByTestId("queue-list-tray")).toHaveAttribute("data-session-id", "sess-9");
  });

  it("names the ask and severity of the item it acts on", () => {
    matchPhone(true);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("queue-list-tray-ask")).toHaveTextContent(/High/);
  });

  it("keeps Approve and Deny off for an auto-resolved row", async () => {
    matchPhone(true);
    provide(items, { autoResolvedRules: { "sess-9": "allow-git" } });
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("queue-approve-sess-9")); });
    expect(mockApprove).not.toHaveBeenCalled();
    expect(screen.getByTestId("queue-list-tray")).toHaveTextContent("Auto-resolved by rule: allow-git");
  });

  it("renders no in-row action group on a phone for a row with no extras (no stranded block)", () => {
    matchPhone(true);
    render(<ReviewQueuePanel density="dense" />);
    fireEvent.focus(screen.getByTestId("review-item-sess-2"));
    expect(screen.queryByTestId("acknowledge-sess-2")).toBeNull();
  });

  it("marks only the decision buttons for hiding on a phone; extras stay in the row", () => {
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("approve-sess-9")).toHaveAttribute("data-decision");
    fireEvent.focus(screen.getByTestId("review-item-sess-2"));
    expect(screen.getByTestId("acknowledge-sess-2")).toHaveAttribute("data-decision");
  });

  it("has no axe violations with the strip, open menu and tray on screen", async () => {
    matchPhone(true);
    const { container } = render(<ReviewQueuePanel density="dense" />);
    fireEvent.click(screen.getByTestId("queue-strip-more"));
    const results = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(results.violations.map((v) => `${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
  });

  it("keeps Approve and Deny off while offline, with the reason in the note", async () => {
    matchPhone(true);
    Object.defineProperty(window.navigator, "onLine", { value: false, configurable: true });
    render(<ReviewQueuePanel density="dense" />);
    await act(async () => { fireEvent.click(screen.getByTestId("queue-approve-sess-9")); });
    expect(mockApprove).not.toHaveBeenCalled();
    expect(screen.getByTestId("queue-approve-sess-9")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-list-tray")).toHaveTextContent("Needs connection");
  });
});

describe("dense layout with only informational items", () => {
  const info = ["i1", "i2", "i3"].map((id) => makeReviewItem({ sessionId: id, sessionName: `Info ${id}`, priority: Priority.LOW }));

  it("opens the informational section by default and counts it beside the headline", () => {
    provide(info);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.getByTestId("review-item-i1")).toBeVisible();
    expect(screen.getByTestId("queue-strip-count")).toHaveTextContent("0 need you");
    expect(screen.getByTestId("queue-strip-info")).toHaveTextContent("3 info");
    expect(screen.getByTestId("needs-decision-empty")).toHaveTextContent("Informational items are below");
  });

  it("legacy keeps the informational section collapsed and the full empty state", () => {
    provide(info);
    render(<ReviewQueuePanel density="legacy" />);
    expect(screen.queryByTestId("review-item-i1")).toBeNull();
    expect(screen.getByTestId("needs-decision-empty")).toHaveTextContent("All caught up");
  });

  it("keeps the informational section collapsed when something needs a decision", () => {
    provide([...info, makeReviewItem({ sessionId: "m1", sessionName: "Medium", priority: Priority.MEDIUM })]);
    render(<ReviewQueuePanel density="dense" />);
    expect(screen.queryByTestId("review-item-i1")).toBeNull();
    expect(screen.getByTestId("queue-strip-info")).toHaveTextContent("3 info");
  });
});

describe("stepping order handed to the page", () => {
  it("lists what needs a decision before informational items", () => {
    const low = makeReviewItem({ sessionId: "low1", sessionName: "Low", priority: Priority.LOW });
    const high = makeReviewItem({ sessionId: "high1", sessionName: "High", priority: Priority.HIGH });
    provide([low, high]);
    const onItemsChange = jest.fn();
    render(<ReviewQueuePanel density="dense" onItemsChange={onItemsChange} />);
    const last = onItemsChange.mock.calls[onItemsChange.mock.calls.length - 1][0] as ReviewItem[];
    expect(last.map((i) => i.sessionId)).toEqual(["high1", "low1"]);
  });
});
