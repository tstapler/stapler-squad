/**
 * Dense layout page behaviour: history (open pushes once, steps replace, close returns to the list), Back closing
 * the detail, and the ask-first detail starting no select-to-ready sample until the terminal is opened.
 */
import React from "react";
import { render, act, fireEvent } from "@testing-library/react";
import { AttentionReason, Priority, type ReviewItem, type Session } from "@/gen/session/v1/types_pb";
import type { QueueDetailConfig } from "@/components/sessions/queue/queueDetail";

const mockBegin = jest.fn();
const mockPush = jest.fn();
const mockReplace = jest.fn();
const mockBack = jest.fn();
let mockSessionParam: string | null = null;
let onSessionClick: ((id: string) => void) | undefined;
let onItemsChange: ((items: ReviewItem[]) => void) | undefined;
let detail: { onNext?: () => void; onClose?: () => void; onApprovalResolved?: () => void; queueDetail?: QueueDetailConfig } = {};
let mockDensity: "dense" | "legacy" = "dense";

jest.mock("@/lib/telemetry/selectToReady", () => ({
  selectToReady: { begin: (...a: unknown[]) => mockBegin(...a), setSink: jest.fn() },
}));
jest.mock("@/lib/features/reviewQueueFlags", () => ({
  useReviewQueueFlags: () => ({ density: mockDensity, prefetchCap: 0 }),
}));
jest.mock("@/lib/nav", () => ({
  useSearchParams: () => ({ get: (k: string) => (k === "session" ? mockSessionParam : null) }),
  useRouter: () => ({ push: mockPush, replace: mockReplace, back: mockBack }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: jest.fn() }));
jest.mock("@/lib/hooks/useFocusTrap", () => ({ useFocusTrap: jest.fn() }));
jest.mock("@/lib/hooks/useKeyboard", () => ({ useKeyboard: jest.fn() }));
jest.mock("@/lib/hooks/useWatchBacklogItems", () => ({ useWatchBacklogItems: jest.fn(() => ({ items: [], connectionState: "live" })) }));
jest.mock("@/lib/api/guidanceApi", () => ({ useAnswerGuidanceRequestMutation: () => [jest.fn(), {}], useListAllPendingGuidanceRequestsQuery: () => ({ data: [] }) }));
jest.mock("@/components/sessions/ReviewQueuePanel", () => ({
  ReviewQueuePanel: (p: { onItemsChange?: typeof onItemsChange; onSessionClick?: typeof onSessionClick }) => {
    onItemsChange = p.onItemsChange;
    onSessionClick = p.onSessionClick;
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
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { useKeyboard } from "@/lib/hooks/useKeyboard";

const session = (id: string) => ({ id, title: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [] }) as unknown as Session;
const item = (id: string, reason: AttentionReason) =>
  ({ sessionId: id, sessionName: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [], reason, metadata: {} }) as unknown as ReviewItem;
// a, b are approvals (ask-first on a phone); c is stuck (terminal-first).
const ITEMS = [item("a", AttentionReason.APPROVAL_PENDING), item("b", AttentionReason.APPROVAL_PENDING), item("c", AttentionReason.STALE)];

function mount(items: ReviewItem[] = ITEMS) {
  (useReviewQueueContext as jest.Mock).mockReturnValue({ items, loading: false, error: null, lastUpdatedAt: Date.now(), acknowledgeSession: jest.fn().mockResolvedValue(undefined) });
  (useSessionServiceContext as jest.Mock).mockReturnValue({ sessions: items.map((i) => session(i.sessionId)), loading: false, error: null, connectionState: "connected", systemMemoryPct: 0 });
  const view = render(<ReviewQueuePage />);
  act(() => onItemsChange?.(items));
  return view;
}

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  mockSessionParam = null;
  mockDensity = "dense";
  detail = {};
  onSessionClick = undefined;
  onItemsChange = undefined;
});
afterEach(() => jest.useRealTimers());

describe("dense layout history", () => {
  it("pushes one entry on open and replaces on every step", () => {
    mount();
    act(() => onSessionClick?.("a"));
    expect(mockPush).toHaveBeenCalledTimes(1);
    expect(mockPush).toHaveBeenCalledWith("/review-queue?session=a");
    act(() => detail.onNext?.());
    act(() => detail.onNext?.());
    expect(mockPush).toHaveBeenCalledTimes(1);
    expect(mockReplace).toHaveBeenNthCalledWith(1, "/review-queue?session=b");
    expect(mockReplace).toHaveBeenNthCalledWith(2, "/review-queue?session=c");
  });

  it("closes through Back when it pushed the entry, so Back leaves the detail in one press", () => {
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onNext?.());
    act(() => detail.onClose?.());
    expect(mockBack).toHaveBeenCalledTimes(1);
    expect(mockPush).toHaveBeenCalledTimes(1);
  });

  it("replaces instead of Back when the detail came from a deep link (no list entry to return to)", () => {
    mockSessionParam = "b";
    mount();
    act(() => detail.onClose?.());
    expect(mockBack).not.toHaveBeenCalled();
    expect(mockReplace).toHaveBeenCalledWith("/review-queue");
  });

  it("closes the modal when the browser Back removes ?session=", () => {
    mockSessionParam = "b";
    const view = mount();
    expect(view.queryByTestId("session-detail")).not.toBeNull();
    mockSessionParam = null;
    view.rerender(<ReviewQueuePage />);
    expect(view.queryByTestId("session-detail")).toBeNull();
  });

  it("opens the modal for a deep link", () => {
    mockSessionParam = "b";
    const view = mount();
    expect(view.queryByTestId("session-detail")).not.toBeNull();
  });

  it("treats a click while a detail is open (] and [ shortcuts) as a replace, so Close returns to the list", () => {
    mount();
    act(() => onSessionClick?.("a"));
    act(() => onSessionClick?.("b"));
    expect(mockPush).toHaveBeenCalledTimes(1);
    expect(mockReplace).toHaveBeenCalledWith("/review-queue?session=b");
    act(() => detail.onClose?.());
    expect(mockBack).toHaveBeenCalledTimes(1);
  });

  it("legacy keeps a push per step and per close", () => {
    mockDensity = "legacy";
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onNext?.());
    act(() => detail.onClose?.());
    expect(mockReplace).not.toHaveBeenCalled();
    expect(mockPush.mock.calls.map((c) => c[0])).toEqual(["/review-queue?session=a", "/review-queue?session=b", "/review-queue"]);
    expect(detail.queueDetail).toBeUndefined();
  });
});

describe("dense layout ask-first terminal timing", () => {
  it("passes a queue detail and stamps no sample when an approval opens ask-first", () => {
    mount();
    act(() => onSessionClick?.("a"));
    expect(detail.queueDetail?.mode).toBe("ask");
    expect(mockBegin).not.toHaveBeenCalled();
  });

  it("stamps a click sample only when the operator opens the terminal", () => {
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.queueDetail?.onOpenTerminal());
    expect(mockBegin).toHaveBeenCalledTimes(1);
    expect(mockBegin).toHaveBeenCalledWith("a", "click");
  });

  it("stamps on open for a terminal-first item, and a step onto an ask-first item stamps nothing", () => {
    mount();
    act(() => onSessionClick?.("c"));
    expect(detail.queueDetail?.mode).toBe("terminal");
    expect(mockBegin).toHaveBeenCalledWith("c", "click");
    mockBegin.mockClear();
    act(() => detail.onNext?.()); // c wraps to a (approval)
    expect(mockBegin).not.toHaveBeenCalled();
  });
});

describe("dense layout delayed auto-advance", () => {
  it("does not advance past an item the operator stepped to while the advance was pending", () => {
    jest.useFakeTimers();
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onApprovalResolved?.()); // advance is queued for a, 300 ms out
    act(() => detail.onNext?.()); // the operator steps to b first
    mockReplace.mockClear();
    act(() => { jest.advanceTimersByTime(500); });
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("skips informational items when something still needs a decision, and falls back to them otherwise", () => {
    jest.useFakeTimers();
    const info = (id: string) => ({ ...item(id, AttentionReason.IDLE), priority: Priority.LOW }) as ReviewItem;
    const need = (id: string) => ({ ...item(id, AttentionReason.APPROVAL_PENDING), priority: Priority.HIGH }) as ReviewItem;
    mount([need("a"), info("b"), need("c")]);
    act(() => onSessionClick?.("a"));
    act(() => detail.onApprovalResolved?.());
    act(() => { jest.advanceTimersByTime(500); });
    expect(mockReplace).toHaveBeenCalledWith("/review-queue?session=c"); // not the informational b
  });

  it("falls back to an informational item when nothing else needs a decision", () => {
    jest.useFakeTimers();
    const info = (id: string) => ({ ...item(id, AttentionReason.IDLE), priority: Priority.LOW }) as ReviewItem;
    const need = (id: string) => ({ ...item(id, AttentionReason.APPROVAL_PENDING), priority: Priority.HIGH }) as ReviewItem;
    mount([need("a"), info("b")]);
    act(() => onSessionClick?.("a"));
    act(() => detail.onApprovalResolved?.());
    act(() => { jest.advanceTimersByTime(500); });
    expect(mockReplace).toHaveBeenCalledWith("/review-queue?session=b");
  });

  it("still advances when the operator stayed on the resolved item", () => {
    jest.useFakeTimers();
    mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onApprovalResolved?.());
    act(() => { jest.advanceTimersByTime(500); });
    expect(mockReplace).toHaveBeenCalledWith("/review-queue?session=b");
  });
});

describe("dense desktop master-detail (R1 V3)", () => {
  const setWide = (wide: boolean) => {
    window.matchMedia = jest.fn().mockImplementation((query: string) => ({
      matches: wide && query.includes("min-width: 961px"), media: query, onchange: null,
      addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn(),
    }));
  };
  afterEach(() => setWide(false));

  it("renders the detail as a right pane beside the list, not a modal, and leaves focus in the list", () => {
    setWide(true);
    const view = mount();
    expect(view.getByTestId("queue-detail-pane")).toHaveTextContent("Select an item to review");
    act(() => onSessionClick?.("a"));
    expect(view.getByTestId("queue-detail-pane")).toContainElement(view.getByTestId("session-detail"));
    expect(view.queryByRole("dialog")).toBeNull();
    const trap = (jest.requireMock("@/lib/hooks/useFocusTrap") as { useFocusTrap: jest.Mock }).useFocusTrap;
    expect(trap).toHaveBeenLastCalledWith(expect.anything(), false, expect.anything());
  });

  it("keeps the modal at 960 px and below", () => {
    setWide(false);
    const view = mount();
    act(() => onSessionClick?.("a"));
    expect(view.queryByTestId("queue-detail-pane")).toBeNull();
    expect(view.getByRole("dialog")).toContainElement(view.getByTestId("session-detail"));
  });

  it("keeps the modal on a wide screen with the flag off", () => {
    setWide(true);
    mockDensity = "legacy";
    const view = mount();
    act(() => onSessionClick?.("a"));
    expect(view.queryByTestId("queue-detail-pane")).toBeNull();
    expect(view.getByRole("dialog")).toBeInTheDocument();
  });

  it("closing the pane clears the detail and returns the placeholder", () => {
    setWide(true);
    const view = mount();
    act(() => onSessionClick?.("a"));
    act(() => detail.onClose?.());
    expect(view.queryByTestId("session-detail")).toBeNull();
    expect(view.getByTestId("queue-detail-pane")).toHaveTextContent("Select an item to review");
  });

  it("Escape from the list closes the pane even though focus stays on a row button, but not from an editable target", () => {
    setWide(true);
    const view = mount();
    act(() => onSessionClick?.("a"));
    const box = document.createElement("textarea");
    document.body.appendChild(box);
    fireEvent.keyDown(box, { key: "Escape" });
    expect(view.queryByTestId("session-detail")).not.toBeNull();
    box.remove();
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(view.queryByTestId("session-detail")).toBeNull();
  });

  it("closes the pane exactly once on Escape from the page body (the page-level handler stands down)", () => {
    setWide(true);
    mount();
    act(() => onSessionClick?.("a"));
    mockBack.mockClear();
    mockReplace.mockClear();
    const handlers = (jest.requireMock("@/lib/hooks/useKeyboard").useKeyboard as jest.Mock).mock.calls.at(-1)?.[0] as { Escape: () => void };
    act(() => handlers.Escape());
    expect(mockBack).not.toHaveBeenCalled();
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(mockBack.mock.calls.length + mockReplace.mock.calls.length).toBe(1);
  });

  it("closes the phone modal once on Escape from inside the dialog (focus on a control the page handler ignores)", () => {
    setWide(false);
    const view = mount();
    act(() => onSessionClick?.("a"));
    mockBack.mockClear();
    mockReplace.mockClear();
    fireEvent.keyDown(view.getByRole("dialog"), { key: "Escape" });
    expect(mockBack.mock.calls.length + mockReplace.mock.calls.length).toBe(1);
    expect(view.queryByRole("dialog")).toBeNull();
  });
});

describe("dense detail chrome stays compact", () => {
  it("keeps the queue detail config for a selected session the panel's visible list dropped but the store still holds", () => {
    mount();
    act(() => onSessionClick?.("a"));
    expect(detail.queueDetail).toBeDefined();
    // "a" turns ACTIVE: filtered from the visible list, still in the unfiltered store.
    act(() => onItemsChange?.(ITEMS.filter((i) => i.sessionId !== "a")));
    expect(detail.queueDetail).toBeDefined();
    expect(detail.queueDetail?.item.sessionId).toBe("a");
  });
});

describe("legacy ? with single-character shortcuts setting", () => {
  const pressHelp = () => {
    const calls = (useKeyboard as jest.Mock).mock.calls;
    act(() => calls[calls.length - 1][0]["?"]());
  };

  it("opens the help while on and not while off", () => {
    mockDensity = "legacy";
    const view = mount();
    act(() => setSingleCharEnabled(false));
    pressHelp();
    expect(view.queryByText("Keyboard Shortcuts")).toBeNull();
    act(() => setSingleCharEnabled(true));
    pressHelp();
    expect(view.queryByText("Keyboard Shortcuts")).not.toBeNull();
    expect(view.queryByText("Next queue item")).not.toBeNull();
    act(() => setSingleCharEnabled(false));
    expect(view.queryByText("Next queue item")).toBeNull();
    expect(view.queryByText("Close dialog or modal")).not.toBeNull();
  });
});
