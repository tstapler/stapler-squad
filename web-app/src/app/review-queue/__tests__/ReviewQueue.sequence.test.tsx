/**
 * Dense page: Prev/Next, [ and ], the tray stepper's neighbour label and "Item N of M" all read one sequence
 * (sessions, then questions, then plans). Stepping onto a question or plan opens its backlog item, as the lanes do.
 */
import React from "react";
import { render, act, fireEvent } from "@testing-library/react";
import { AttentionReason, SessionStatus, type ReviewItem, type Session } from "@/gen/session/v1/types_pb";
import type { QueueDetailConfig } from "@/components/sessions/queue/queueDetail";

const mockPush = jest.fn();
const mockReplace = jest.fn();
let onSessionClick: ((id: string) => void) | undefined;
let onItemsChange: ((items: ReviewItem[]) => void) | undefined;
let panelProps: { denseChrome?: { sequenceTotal?: number } } = {};
let detail: { onNext?: () => void; onPrevious?: () => void; queuePosition?: number; queueTotal?: number; showNavigation?: boolean; queueDetail?: QueueDetailConfig } = {};
let mockDensity: "dense" | "legacy" = "dense";
let mockGuidance: Array<Record<string, unknown>> = [];
let mockPlans: Array<{ id: string; title: string }> = [];

jest.mock("@/lib/features/reviewQueueFlags", () => ({
  useReviewQueueFlags: () => ({ density: mockDensity, snapshotFirst: false, prefetchCap: 0 }),
}));
jest.mock("@/lib/nav", () => ({
  Link: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
  useSearchParams: () => ({ get: () => null }),
  useRouter: () => ({ push: mockPush, replace: mockReplace, back: jest.fn() }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: jest.fn() }));
jest.mock("@/lib/hooks/useFocusTrap", () => ({ useFocusTrap: jest.fn() }));
jest.mock("@/lib/hooks/useKeyboard", () => ({ useKeyboard: jest.fn() }));
jest.mock("@/lib/hooks/useWatchBacklogItems", () => ({ useWatchBacklogItems: () => ({ items: mockPlans, connectionState: "live" }) }));
jest.mock("@/lib/backlog/itemActions", () => ({ getAvailableActions: () => ({ actions: new Set(["approve_plan"]) }) }));
jest.mock("@/lib/api/guidanceApi", () => ({ useAnswerGuidanceRequestMutation: () => [jest.fn(), {}], useListAllPendingGuidanceRequestsQuery: () => ({ data: mockGuidance }) }));
jest.mock("@/components/sessions/ReviewQueuePanel", () => ({
  ReviewQueuePanel: (p: typeof panelProps & { onItemsChange?: typeof onItemsChange; onSessionClick?: typeof onSessionClick }) => {
    onItemsChange = p.onItemsChange;
    onSessionClick = p.onSessionClick;
    panelProps = p;
    return null;
  },
}));
jest.mock("@/components/sessions/SessionDetail", () => ({
  SessionDetail: (p: typeof detail) => {
    detail = p;
    return <div data-testid="session-detail" />;
  },
}));
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: jest.fn() }));
jest.mock("@/lib/contexts/SessionServiceContext", () => ({ useSessionServiceContext: jest.fn() }));

import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useSessionServiceContext } from "@/lib/contexts/SessionServiceContext";
import ReviewQueuePage from "../page";

const session = (id: string) => ({ id, title: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [] }) as unknown as Session;
const item = (id: string) =>
  ({ sessionId: id, sessionName: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [], reason: AttentionReason.STALE, metadata: {} }) as unknown as ReviewItem;
const question = (id: string, itemId: string) => ({ id, scope: "backlog-item", itemId, questionText: `[Owner action] ${id}?` });

function mount(ids = ["a", "b"]) {
  const items = ids.map(item);
  (useReviewQueueContext as jest.Mock).mockReturnValue({ items, loading: false, error: null, lastUpdatedAt: Date.now(), acknowledgeSession: jest.fn().mockResolvedValue(undefined) });
  (useSessionServiceContext as jest.Mock).mockReturnValue({ sessions: ids.map(session), loading: false, error: null, connectionState: "connected", systemMemoryPct: 0 });
  const view = render(<ReviewQueuePage />);
  act(() => onItemsChange?.(items));
  return view;
}

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  mockDensity = "dense";
  mockGuidance = [question("g1", "item-g1")];
  mockPlans = [{ id: "plan-1", title: "Plan one" }];
  detail = {};
  panelProps = {};
});

describe("dense one-sequence stepping", () => {
  it("counts sessions, questions and plans in one 'N of M' and passes the same total to the list rows", () => {
    mount();
    act(() => onSessionClick?.("a"));
    expect([detail.queuePosition, detail.queueTotal]).toEqual([1, 4]);
    expect(panelProps.denseChrome?.sequenceTotal).toBe(4);
  });

  it("Next walks session b, then opens the question's backlog item, then the plan's; no entry is skipped", () => {
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onNext?.());
    expect(mockReplace).toHaveBeenLastCalledWith("/review-queue?session=b");
    expect(detail.queuePosition).toBe(2);
    act(() => detail.onNext?.());
    expect(mockPush).toHaveBeenLastCalledWith("/backlog?item=item-g1");
  });

  it("Previous from the first session wraps to the last entry (the plan) and opens its backlog item", () => {
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onPrevious?.());
    expect(mockPush).toHaveBeenLastCalledWith("/backlog?item=plan-1");
  });

  it("] and [ use the same sequence as the detail buttons", () => {
    mount();
    act(() => onSessionClick?.("a"));
    fireEvent.keyDown(document.body, { key: "]" });
    expect(mockReplace).toHaveBeenLastCalledWith("/review-queue?session=b");
    fireEvent.keyDown(document.body, { key: "[" });
    expect(mockReplace).toHaveBeenLastCalledWith("/review-queue?session=a");
  });

  it("] with nothing open opens the first queue item", () => {
    mount();
    fireEvent.keyDown(document.body, { key: "]" });
    expect(mockPush).toHaveBeenLastCalledWith("/review-queue?session=a");
  });

  it("shows navigation when only a question follows a single session (a queue-only count would hide it)", () => {
    mount(["a"]);
    act(() => onSessionClick?.("a"));
    expect(detail.showNavigation).toBe(true);
    expect(detail.queueTotal).toBe(3);
  });

  it("a question without a backlog item is not in the sequence", () => {
    mockGuidance = [{ id: "g9", scope: "backlog-item", questionText: "[Owner action] x?" }];
    mockPlans = [];
    mount();
    act(() => onSessionClick?.("a"));
    expect(detail.queueTotal).toBe(2);
  });

  it("with all lanes empty it steps only sessions, as before", () => {
    mockGuidance = [];
    mockPlans = [];
    mount();
    act(() => onSessionClick?.("a"));
    expect(detail.queueTotal).toBe(2);
    act(() => detail.onNext?.());
    act(() => detail.onNext?.());
    expect(mockReplace).toHaveBeenLastCalledWith("/review-queue?session=a");
    expect(mockPush).toHaveBeenCalledTimes(1); // only the initial open
  });

  it("legacy keeps the queue-only count and stepping", () => {
    mockDensity = "legacy";
    mount();
    act(() => onSessionClick?.("a"));
    expect(detail.queueTotal).toBe(2);
    act(() => detail.onNext?.());
    act(() => detail.onNext?.());
    expect(mockPush).not.toHaveBeenCalledWith(expect.stringContaining("/backlog"));
    fireEvent.keyDown(document.body, { key: "]" }); // the panel is mocked: no legacy hook, and the dense one is off
    expect(mockPush).not.toHaveBeenCalledWith(expect.stringContaining("/backlog"));
  });

  it("keeps queued sessions out of the Working lane even when the queue id is the session title", () => {
    mockDensity = "legacy";
    const q = [item("needs-you")];
    const uuidSession = { ...session("uuid-1"), title: "needs-you", status: SessionStatus.ACTIVE } as unknown as Session;
    const busy = { ...session("uuid-2"), title: "busy", status: SessionStatus.ACTIVE } as unknown as Session;
    (useReviewQueueContext as jest.Mock).mockReturnValue({ items: q, loading: false, error: null, lastUpdatedAt: Date.now(), acknowledgeSession: jest.fn() });
    (useSessionServiceContext as jest.Mock).mockReturnValue({ sessions: [uuidSession, busy], loading: false, error: null, connectionState: "connected", systemMemoryPct: 0 });
    const { getByTestId } = render(<ReviewQueuePage />);
    act(() => onItemsChange?.(q));
    const lane = getByTestId("working-sessions-section");
    expect(lane).toHaveTextContent("busy");
    expect(lane).not.toHaveTextContent("needs-you");
  });

  it("keeps a queued session out of the Working lane while a queue filter hides it from the list", () => {
    mockDensity = "legacy";
    const q = [item("needs-you")];
    const s1 = { ...session("uuid-1"), title: "needs-you", status: SessionStatus.ACTIVE } as unknown as Session;
    (useReviewQueueContext as jest.Mock).mockReturnValue({ items: q, loading: false, error: null, lastUpdatedAt: Date.now(), acknowledgeSession: jest.fn() });
    (useSessionServiceContext as jest.Mock).mockReturnValue({ sessions: [s1], loading: false, error: null, connectionState: "connected", systemMemoryPct: 0 });
    const { queryByTestId } = render(<ReviewQueuePage />);
    act(() => onItemsChange?.([])); // the panel's filters emit nothing
    expect(queryByTestId("working-sessions-section")).toBeNull();
  });
});
